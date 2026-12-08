import type {StructuredContent,TableColumn,TableRow,NativeSource,SourceResolution} from './focus-contract'
export type StructuredKind='wb01.kanban'|'wb03.table'
export type CellKind=TableColumn['type']
export const cellKinds:CellKind[]=['text','integer','decimal','boolean','date','entity','file','projection']

export function copyStructured(value:StructuredContent,type:StructuredKind):StructuredContent{
  if(type==='wb01.kanban')return {title:value.title,cards:(value.cards ?? []).map(c=>({id:c.id,title:c.title,body:c.body ?? '',references:[...(c.references ?? [])]}))}
  return {title:value.title,
    columns:(value.columns ?? []).map(c=>({id:c.id,name:c.name,type:c.type,...(c.entityColumnId?{entityColumnId:c.entityColumnId}:{}),...(c.attributeId?{attributeId:c.attributeId}:{})})),
    rows:(value.rows ?? []).map(r=>({id:r.id,cells:Object.fromEntries(Object.entries(r.cells ?? {}).sort(([a],[b])=>lexical(a,b))),...(r.name?{name:r.name}:{})})),
    ...(value.sort?{sort:{columnId:value.sort.columnId,descending:!!value.sort.descending}}:{}),
    ...(value.filter?{filter:{columnId:value.filter.columnId,text:value.filter.text ?? ''}}:{})}

}
export function rowLabels(rows:TableRow[]){
  return new Map(rows.map((row,i)=>[row.id,row.name?.trim()?row.name:String(i+1)]))
}
export function renameRow(row:TableRow,name:string){
  if(name)row.name=name
  else delete row.name
}

export function reorder<T>(items:T[],from:number,to:number){
  if(from<0 || from>=items.length || to<0 || to>=items.length)return items
  const result=[...items],moved=result.splice(from,1)[0]
  result.splice(to,0,moved)
  return result
}

export function validLiteral(value:string,type:CellKind){
  switch(type){
    case 'integer':return /^[+-]?\d+$/.test(value)
    case 'decimal':return /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)$/.test(value)
    case 'boolean':return value==='true' || value==='false'
    case 'date':{
      if(!/^\d{4}-\d\d-\d\d$/.test(value) || value.startsWith('0000'))return false
      const day=new Date(value+'T00:00:00Z')
      return Number.isFinite(day.getTime()) && day.toISOString().slice(0,10)===value
    }
    case 'entity':case 'file':return /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(value)
    case 'projection':return false
    default:return true
  }
}

const lexical=(a:string,b:string)=>a<b?-1:a>b?1:0
const numericLiteral=/^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/
function decimalParts(value:string){
  const [coefficient,exponent='0']=value.replace(/^[+-]/,'').split(/[eE]/)
  const [whole,fraction='']=coefficient.split('.')
  const digits=whole+fraction,first=digits.search(/[1-9]/)
  if(first<0)return {sign:0,order:0n,digits:''}
  // Keep the decimal-point position separately, even for extreme exponents.
  return {sign:value[0]==='-'?-1:1,order:BigInt(whole.length-first)+BigInt(exponent),digits:digits.slice(first).replace(/0+$/,'')}
}
function compareParts(a:ReturnType<typeof decimalParts>,b:ReturnType<typeof decimalParts>){
  if(a.sign!==b.sign)return a.sign-b.sign
  const order=a.order<b.order?-1:a.order>b.order?1:0
  return (order || lexical(a.digits,b.digits))*a.sign || 0
}
export function compareDecimal(a:string,b:string){return compareParts(decimalParts(a),decimalParts(b))}

export function titleIssue(title:string,label:string){
  if(!title.trim())return label+' needs a title.'
  if(/\p{Cc}|[\uD800-\uDFFF]/u.test(title))return label+' title contains an unsupported character.'
  if(new TextEncoder().encode(title).length>320)return label+' title exceeds 320 UTF-8 bytes.'
  return ''
}

export function structuredIssue(value:StructuredContent,type:StructuredKind,saved?:StructuredContent){
  const issue=titleIssue(value.title,type==='wb01.kanban'?'Kanban column':'Table')
  if(issue)return issue
  if(type==='wb01.kanban'){
    for(const [i,card] of (value.cards ?? []).entries()){
      const issue=titleIssue(card.title,'Card '+(i+1))
      if(issue)return issue
    }
    return ''
  }
  for(const [i,row] of (value.rows ?? []).entries()){
    if(row.name){
      const issue=titleIssue(row.name,'Row '+(i+1))
      if(issue)return issue
    }
  }
  const columns=value.columns ?? []
  for(const col of columns){
    const nameIssue=titleIssue(col.name,'Table column '+(columns.indexOf(col)+1))
    if(nameIssue)return nameIssue
    const previous=saved?.columns?.find(c=>c.id===col.id)
    if(previous && previous.type!==col.type){
      const submitted=new Map(value.rows?.map(r=>[r.id,r.cells[col.id]]))
      for(const r of saved?.rows ?? []){
        const original=r.cells[col.id]
        if(original!==undefined && (submitted.get(r.id)===undefined || !validLiteral(original,col.type))){
          return 'Apply any source value or removal changes before converting '+col.name+'.'
        }
      }
    }
    if(col.type==='projection' && (!col.attributeId || !columns.some(c=>c.id===col.entityColumnId && c.type==='entity')))return 'Choose an Entity column and schema attribute for '+col.name+'.'
    for(const [i,row] of (value.rows ?? []).entries()){
      const cell=row.cells[col.id]
      if(cell!==undefined && !validLiteral(cell,col.type))return 'Row '+(i+1)+', '+col.name+' needs a valid '+col.type+' value.'
    }
  }
  return ''
}
export function referenceIds(value:StructuredContent){
  const ids=new Set<string>()
  for(const c of value.columns ?? []){
    if(c.type==='projection' && c.attributeId)ids.add(c.attributeId)
    if(c.type==='entity' || c.type==='file')for(const row of value.rows ?? [])if(row.cells[c.id])ids.add(row.cells[c.id])
  }
  return [...ids]
}
interface Cell {label:string;value?:string;type?:string}
export function tableReader(value:StructuredContent,catalog:NativeSource[]|undefined,resolved:SourceResolution[]){
  const lookup=new Map(resolved.map(r=>[r.id,r]))
  const attributes=new Map((catalog ?? []).filter(s=>s.kind==='attribute' && s.schemaId).map(s=>[s.parentId+'/'+s.schemaId,s]))
  function source(id:string|undefined,kind:string):NativeSource|Cell{
    if(!id)return {label:'Empty'}
    const row=lookup.get(id)
    if(!row || row.status==='unavailable')return {label:'Unavailable'}
    if(row.status==='missing')return {label:'Missing'}
    if(row.source?.kind!==kind)return {label:'Incompatible'}
    return row.source
  }
  return (row:TableRow,col:TableColumn):Cell=>{
    const raw=row.cells[col.id]
    if(col.type==='projection'){
      const parent=value.columns?.find(c=>c.id===col.entityColumnId)
      if(parent?.type!=='entity')return {label:'Incompatible'}
      const entity=source(row.cells[parent.id],'entity')
      if('label' in entity)return entity
      const schema=source(col.attributeId,'schema')
      if('label' in schema)return schema
      if(entity.domain!==schema.parentId)return {label:'Incompatible'}
      if(!catalog)return {label:'Unavailable'}
      const attribute=attributes.get(entity.id+'/'+schema.id)
      if(!attribute)return {label:'Empty'}
      if(attribute.valueType!==schema.valueType)return {label:'Incompatible'}
      if(!attribute.value)return {label:'Empty'}
      return {label:attribute.value,value:attribute.value,type:schema.valueType}
    }
    if(raw===undefined || raw==='')return {label:'Empty'}
    if(col.type==='entity' || col.type==='file'){
      const result=source(raw,col.type)
      if('label' in result)return result
      const name=result.alias || result.name
      return {label:name,value:name}
    }
    return {label:raw,value:raw,type:col.type}
  }
}

export function visibleRows(value:StructuredContent,read:ReturnType<typeof tableReader>){
  let rows=value.rows ?? []
  const filter=value.columns?.find(c=>c.id===value.filter?.columnId)
  if(filter && value.filter?.text){
    const text=value.filter.text.toLocaleLowerCase()
    rows=rows.filter(r=>read(r,filter).label.toLocaleLowerCase().includes(text))
  }
  const sort=value.columns?.find(c=>c.id===value.sort?.columnId)
  if(!sort)return rows
  return rows.map(row=>{
    const cell=read(row,sort)
    const numeric=cell.type==='integer' || cell.type==='decimal'
    const number=numeric && cell.value && numericLiteral.test(cell.value)?decimalParts(cell.value):undefined
    return {row,cell,number}
  }).sort((a,b)=>{
    if(a.cell.value===undefined || b.cell.value===undefined)return Number(a.cell.value===undefined)-Number(b.cell.value===undefined)
    if(!!a.number!==!!b.number)return a.number?-1:1
    const cmp=a.number && b.number?compareParts(a.number,b.number):lexical(a.cell.value,b.cell.value)
    return value.sort?.descending?-cmp:cmp
  }).map(entry=>entry.row)
}

export function conversionPreview(rows:TableRow[],column:TableColumn,type:CellKind,catalog:NativeSource[],saved:TableRow[]=[]){
  const sources=new Map(catalog.map(s=>[s.id,s.kind]))
  const stored=new Map(saved.filter(r=>r.cells[column.id]!==undefined).map(r=>[r.id,r.cells[column.id]]))
  const byId=new Map(rows.map(r=>[r.id,r]))
  const ids=new Set([...stored.keys(),...rows.filter(r=>r.cells[column.id]!==undefined).map(r=>r.id)])
  return [...ids].map(rowId=>{
    const before=stored.get(rowId),after=byId.get(rowId)?.cells[column.id]
    const valid=after!==undefined && validLiteral(after,type) && (before===undefined || validLiteral(before,type)) &&
      (type!=='entity' && type!=='file' || sources.get(after)===type)
    return {rowId,before:before ?? after,after,valid}
  })
}

export function cardDropIndex(ids:string[],hovered:string|undefined,after:boolean,sourceCard?:string){
  const at=hovered?ids.indexOf(hovered):-1
  const insertion=at<0?ids.length:at+Number(after)
  const start=sourceCard?ids.indexOf(sourceCard):-1
  return start>=0 && start<insertion?insertion-1:insertion
}

// Reapply field edits only when their original identities still exist with
// compatible types. Concurrent inserts, removals and ordering stay authoritative.
export function rebaseFields(saved:StructuredContent,mine:StructuredContent,latest:StructuredContent,type:StructuredKind){
  const merged=copyStructured(latest,type)
  if(saved.title!==mine.title)merged.title=mine.title
  const same=(a:unknown,b:unknown)=>JSON.stringify(a)===JSON.stringify(b)
  const sameIds=(a:{id:string}[],b:{id:string}[])=>same(a.map(v=>v.id),b.map(v=>v.id))
  if(type==='wb01.kanban'){
    const before=saved.cards ?? [],after=mine.cards ?? []
    if(!sameIds(before,after))return
    const live=new Map(merged.cards?.map(c=>[c.id,c]))
    for(const [index,card] of after.entries()){
      const old=before[index],target=live.get(card.id)
      if(same(card,old))continue
      if(!target)return
      if(old.title!==card.title)target.title=card.title
      if(old.body!==card.body)target.body=card.body
      if(!same(old.references,card.references))target.references=[...card.references]
    }
  }else{
    const before=saved.rows ?? [],after=mine.rows ?? []
    if(!sameIds(before,after) || !same(saved.columns,mine.columns) || !same(saved.sort,mine.sort) || !same(saved.filter,mine.filter))return
    const types=new Map(latest.columns?.map(c=>[c.id,c.type])),live=new Map(merged.rows?.map(r=>[r.id,r]))
    for(const [index,row] of after.entries()){
      const old=before[index],target=live.get(row.id)
      if((old.name ?? '')!==(row.name ?? '')){
        if(!target)return
        renameRow(target,row.name ?? '')
      }
      for(const col of saved.columns ?? []){
        if(old.cells[col.id]===row.cells[col.id])continue
        if(!target || types.get(col.id)!==col.type)return
        if(row.cells[col.id]===undefined)delete target.cells[col.id]
        else target.cells[col.id]=row.cells[col.id]
      }
    }
  }
  return merged
}
