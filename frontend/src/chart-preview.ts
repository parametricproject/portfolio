import type {ChartContent,ChartProjection,Scalar,SheetPage,SourceBinding} from './calculation-contract'
import type {NativeElement,NativeSource} from './focus-contract'
import {tableReader,visibleRows} from './structured-content.ts'

type Point=ChartProjection['series'][number]['points'][number]
type ReadColumn=(id:string,first:number,column:number,height:number)=>Promise<SheetPage>
const blank:Scalar={kind:'blank'}
const failure=(text:string):Scalar=>({kind:'error',text})
function typed(kind:string|undefined,value:string|undefined):Scalar{
  if(!value)return blank
  if(kind==='integer' || kind==='decimal'){
    const number=Number(value)
    return Number.isFinite(number)?{kind:'number',number}:failure('overflow')
  }
  if(kind==='boolean')return {kind:'boolean',boolean:value==='true'}
  return kind==='text' || kind==='date'?{kind:'text',text:value}:failure('type')
}
function labelOf(value:Scalar){
  if(value.kind==='number')return String(value.number ?? 0)
  if(value.kind==='boolean')return String(!!value.boolean)
  return value.text ?? ''
}
function point(type:ChartContent['type'],fallback:string,value:Scalar=blank,category:Scalar=blank):Point{
  const p:Point={label:category.kind==='blank' || type==='scatter' && fallback?fallback:labelOf(category),status:'available'}
  if(category.kind==='number')p.x=category.number ?? 0
  if(value.kind==='number')p.y=value.number ?? 0
  else p.status=value.kind==='error'?value.text ?? 'unavailable':value.kind
  if(type==='scatter' && p.x===undefined && p.status==='available')p.status='missing_x'
  return p
}
function tableScalar(cell:ReturnType<ReturnType<typeof tableReader>>):Scalar{
  return cell.value!==undefined?typed(cell.type,cell.value):cell.label==='Empty'?blank:failure(cell.label==='Incompatible'?'type':cell.label.toLowerCase())
}

// Draft mappings read committed scalar values. Saved Charts are projected by Core.
export async function previewSeries(chart:ChartContent,elements:NativeElement[],catalog:NativeSource[]|undefined,read:ReadColumn,current=()=>true):Promise<ChartProjection>{
  const result:ChartProjection={revision:0,series:[]}
  const byId=new Map(catalog?.map(a=>[a.id,a]))
  const resolved=(catalog ?? []).map(source=>({id:source.id,status:'available' as const,source}))
  let remaining=4096,epoch:number|undefined
  async function column(id:string,row:number,c:number,height:number){
    if(!current())throw Error('Preview superseded.')
    const page=await read(id,row,c,height)
    if(epoch!==undefined && page.projectionRevision!==epoch)throw Error('Source values changed. Refresh the preview.')
    epoch=page.projectionRevision
    return page
  }
  function attribute(b:SourceBinding|undefined):Scalar{
    if(!b)return blank
    if(!catalog)return failure('unavailable')
    const a=byId.get(b.attributeId ?? ''),e=byId.get(b.entityId ?? '')
    return a?.kind==='attribute' && e?.kind==='entity' && a.parentId===e.id?typed(a.valueType,a.value):failure('missing')
  }
  function reserve(count:number){remaining-=count;if(remaining<0)throw Error('Narrow the chart to 4,096 points.')}
  if(chart.series.length>16)throw Error('Narrow the chart to 16 series.')
  for(const s of chart.series){
    if(!current())throw Error('Preview superseded.')
    const points:Point[]=[]
    let missingSource=false
    if(s.entities?.length){
      reserve(s.entities.length)
      s.entities.forEach((b,i)=>{
        const e=byId.get(b.entityId ?? ''),a=byId.get(b.attributeId ?? '')
        const label=e?.kind==='entity' && a?.parentId===e.id?[e.alias || e.name,a.name].join(' · '):String(i+1)
        points.push(point(chart.type,label,attribute(b),attribute(s.xEntities?.[i])))
      })
    }else if(s.source){
      const b=s.source,el=elements.find(e=>e.id===b.elementId)
      if(b.kind==='entity'){reserve(1);points.push(point(chart.type,s.label,attribute(b)))}
      else if(b.kind==='table' && el?.type==='wb03.table'){
        const t=el.structured,reader=tableReader(t,catalog,resolved),col=t.columns?.find(c=>c.id===b.columnId),cat=t.columns?.find(c=>c.id===s.categoryColumnId)
        if(!col || s.categoryColumnId && !cat)missingSource=true
        else{
          const rows=visibleRows(t,reader).filter(row=>!b.rowId || row.id===b.rowId)
          reserve(rows.length)
          rows.forEach(row=>{
            const cell=cat && reader(row,cat)
            const category=!cell?.value?blank:cell.type==='integer' || cell.type==='decimal'?typed(cell.type,cell.value):{kind:'text' as const,text:cell.label}
            points.push(point(chart.type,row.name || String((t.rows?.indexOf(row) ?? 0)+1),tableScalar(reader(row,col)),category))
          })
        }
      }else if(b.kind==='sheet' && el?.type==='wb05.spreadsheet'){
        const t=el.sheet,from=t.rows.findIndex(r=>r.id===b.rowId),to=t.rows.findIndex(r=>r.id===(b.endRowId || b.rowId)),c=t.columns.findIndex(c=>c.id===b.columnId),cat=t.columns.findIndex(c=>c.id===s.categoryColumnId)
        if(from<0 || to<0 || c<0 || b.endColumnId && b.endColumnId!==b.columnId || s.categoryColumnId && cat<0)missingSource=true
        else{
          const first=Math.min(from,to),height=Math.abs(to-from)+1
          reserve(height)
          const values=await column(el.id,first,c,height),categories=cat===c?values:cat>=0?await column(el.id,first,cat,height):undefined
          if(values.revision!==el.contentRevision || categories && categories.revision!==values.revision)throw Error('Source changed. Refresh the preview.')
          const ys=new Map((values.cells ?? []).map(c=>[c.rowId,c.value])),xs=new Map(categories?.cells?.map(c=>[c.rowId,c.value]))
          t.rows.slice(first,first+height).forEach((r,i)=>points.push(point(chart.type,String(first+i+1),ys.get(r.id),xs.get(r.id))))
        }
      }else missingSource=true
    }else{
      reserve(s.points?.length ?? 0)
      for(const p of s.points ?? [])points.push(point(chart.type,p.label,p.y===undefined?blank:{kind:'number',number:p.y},p.x===undefined?blank:{kind:'number',number:p.x}))
    }
    if(missingSource){reserve(1);points.push(point(chart.type,s.label,failure('missing')))}
    result.series.push({label:s.label,source:s.source,points})
  }
  const points=result.series.flatMap(s=>s.points)
  if(chart.type==='pie' && points.some(p=>p.y!==undefined && p.y<0))result.error='negative_pie'
  if(!result.error && !points.some(p=>p.status==='available'))result.error='empty'
  if(chart.type==='pie' && !result.error){
    const total=points.reduce((sum,p)=>sum+(p.y ?? 0),0)
    if(total<=0 || !Number.isFinite(total))result.error='invalid_pie_total'
  }
  return result
}
