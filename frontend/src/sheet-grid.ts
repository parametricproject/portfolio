import type {CellInput, CellFormat, Scalar, SheetAxis, SheetAxisEdit, SheetInfo, SheetPage, SheetPatch} from './calculation-contract'

const utf8=new TextEncoder()
export function externalCellInput(value:string){
  return value.startsWith('=') || value.startsWith("'")?"'"+value:value
}
export const pageRows=16, pageColumns=8, batchLimit=4096
export function validSheetSize(rows:number,columns:number){
  return Number.isInteger(rows) && rows>=1 && rows<=4096 && Number.isInteger(columns) && columns>=1 && columns<=256
}
export function columnName(index:number):string{
  let name=''
  for(let n=index+1;n>0;n=Math.floor((n-1)/26))name=String.fromCharCode(65+(n-1)%26)+name
  return name
}
export function cellKey(row:string,column:string){return row+'/'+column}
export function scalarText(value:Scalar|undefined,format?:CellFormat){
  if(!value || value.kind==='blank')return ''
  if(value.kind==='number'){
    const n=value.number ?? 0
    if(format?.number==='fixed2')return n.toFixed(2)
    if(format?.number==='percent')return (n*100).toFixed(2)+'%'
    return String(n)
  }
  if(value.kind==='boolean')return value.boolean?'TRUE':'FALSE'
  return value.text ?? (value.kind==='error'?'Calculation error':'')
}
export function sheetLayout(base:SheetInfo,edits:SheetAxisEdit[]){
  const info={rows:[...base.rows],columns:[...base.columns]}
  for(const op of edits){
    const items=op.axis==='row'?info.rows:info.columns
    const at=items.findIndex(a=>a.id===op.id)
    switch(op.action){
      case 'insert': if(at<0)items.splice(op.index ?? items.length,0,{id:op.id,size:op.size ?? (op.axis==='row'?28:96)});break
      case 'resize': if(at>=0 && op.size)items[at]={id:op.id,size:op.size};break
      case 'delete': if(at>=0)items.splice(at,1);break
      case 'move': if(at>=0)items.splice(op.index ?? 0,0,items.splice(at,1)[0]);break
    }
  }
  return info
}
export function cellTSV(input:string){
  return /["\r\n\t]/.test(input)?'"'+input.replaceAll('"','""')+'"':input
}
export function pasteRows(text:string){
  if(text.length>1024*1024)throw Error('Paste fewer than one MiB at a time.')
  const result:string[][]=[]
  let line:string[]=[],cell='',quoted=false,fields=0
  function finishCell(){
    if(++fields>batchLimit)throw Error('Paste at most 4,096 cells.')
    line.push(cell);cell=''
  }
  for(let i=0;i<text.length;i++){
    const ch=text[i]
    if(quoted && ch==='"'){
      if(text[i+1]==='"'){cell+='"';i++}else quoted=false
    }else if(!quoted && ch==='"' && cell==='')quoted=true
    else if(!quoted && ch==='\t')finishCell()
    else if(!quoted && (ch==='\n' || ch==='\r')){
      finishCell();result.push(line);line=[]
      if(ch==='\r' && text[i+1]==='\n')i++
      if(i+1===text.length)break
    }else cell+=ch
  }
  if(quoted)throw Error('A quoted clipboard cell is incomplete.')
  if(line.length || cell || !result.length || !/[\r\n]$/.test(text)){finishCell();result.push(line)}
  if(result.length*Math.max(...result.map(line=>line.length))>batchLimit)throw Error('Paste at most 4,096 cells.')
  return result
}
// A reordered page can cover non-contiguous committed offsets. Request contiguous
// runs of the original axes so a remote corner never expands into a full sheet.
function runs(base:SheetAxis[],visible:SheetAxis[]){
  const wanted=new Set(visible.map(axis=>axis.id))
  const result:{start:number;count:number}[]=[]
  base.forEach((axis,i)=>{
    if(!wanted.has(axis.id))return
    const last=result.at(-1)
    if(last && last.start+last.count===i)last.count++
    else result.push({start:i,count:1})
  })
  return result
}
export async function readWindow(base:SheetInfo,visible:SheetInfo,revision:number,read:(r:number,c:number,h:number,w:number)=>Promise<SheetPage>,current=()=>true){
  const cells=new Map<string,SheetPage['cells'][number]>()
  const columns=runs(base.columns,visible.columns)
  let epoch:number|undefined
  for(const r of runs(base.rows,visible.rows))for(const c of columns){
    if(!current())return cells
    const page=await read(r.start,c.start,r.count,c.count)
    const generation=page.projectionRevision
    if(epoch!==undefined && epoch!==generation)throw Error('A source changed while loading cells. Retry the page.')
    epoch=generation
    if(page.revision!==revision)throw Error('Spreadsheet changed. Refresh the Focus before editing.')
    for(const cell of page.cells ?? [])cells.set(cellKey(cell.rowId,cell.columnId),cell)
  }
  return cells
}
export function pasteExternal(patch:SheetPatch,values:string[][],rows:SheetAxis[],columns:SheetAxis[],stored:Map<string,SheetPage['cells'][number]>){
  if(values.length>rows.length || values.some(line=>line.length>columns.length))throw Error('Paste exceeds the selected destination.')
  const pending=new Map(patch.cells.map(cell=>[cellKey(cell.rowId,cell.columnId),cell]))
  const changes=values.flatMap((line,i)=>line.map((text,j)=>{
    const rowId=rows[i].id,columnId=columns[j].id,key=cellKey(rowId,columnId)
    const format=(pending.get(key) ?? stored.get(key))?.format
    return {rowId,columnId,input:externalCellInput(text),format}
  }))
  return updateCells(patch,changes)
}
export function updateCells(patch:SheetPatch,changes:CellInput[]){
  const merged=new Map(patch.cells.map(c=>[cellKey(c.rowId,c.columnId),c]))
  const destinations=new Set<string>()
  for(const cell of changes){
    if(utf8.encode(cell.input).length>4096)throw Error('A cell can contain at most 4,096 UTF-8 bytes.')
    if(Object.keys(cell.sources ?? {}).length>256)throw Error('A formula can link at most 256 sources.')
    const key=cellKey(cell.rowId,cell.columnId)
    destinations.add(key);merged.set(key,cell)
  }
  const copies=patch.copies?.filter(p=>!destinations.has(cellKey(p.rowId,p.columnId)))
  if(merged.size+(copies?.length ?? 0)>batchLimit)throw Error('Apply before changing more than 4,096 cells.')
  return {...patch,cells:[...merged.values()],...(copies?{copies}:{})}
}
