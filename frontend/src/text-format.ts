import type {NativeSource,SourceResolution,TextSpan} from './focus-contract'

export type Marks=Omit<TextSpan,'start'|'end'>
export interface TextRange {start:number;end:number}
function marks({start,end,...style}:TextSpan){return style}
function equal(a:Marks,b:Marks){
  const keys=Object.keys(a) as (keyof Marks)[]
  return keys.length===Object.keys(b).length && keys.every(key=>a[key]===b[key])
}

function append(spans:TextSpan[],start:number,end:number,style:Marks){
  if(start>=end || !Object.keys(style).length)return
  const previous=spans.at(-1)
  if(!style.reference && previous?.end===start && equal(marks(previous),style))previous.end=end
  else spans.push({start,end,...style})
}

export function formatRange(spans:TextSpan[],{start,end}:TextRange,patch:Partial<Marks>){
  if(end<=start)return spans
  const points=[...new Set([start,end,...spans.flatMap(s=>[s.start,s.end])])].sort((a,b)=>a-b)
  const result:TextSpan[]=[]
  let index=0
  for(let i=0;i+1<points.length;i++){
    const a=points[i],b=points[i+1]
    while(index<spans.length && spans[index].end<=a)index++
    const style:Marks=spans[index]?.start<=a ? marks(spans[index]) : {}
    if(a>=start && b<=end)Object.assign(style,patch)
    for(const key of Object.keys(style) as (keyof Marks)[])if(style[key]===undefined || style[key]===false)delete style[key]
    append(result,a,b,style)
  }
  return result
}

// Use the browser's pre-edit selection when available, including for repeated text.
export function editRange(before:string,after:string,selection?:TextRange,caret?:number){
  if(selection){
    const {start,end}=selection
    const length=after.length-before.length+end-start
    if(length>=0 && before.slice(0,start)===after.slice(0,start) &&
      before.slice(end)===after.slice(start+length))return {start,end,length}
  }
  if(selection && caret!==undefined && after.length<before.length && selection.start===selection.end){
    const end=caret+before.length-after.length
    if(before.slice(0,caret)+before.slice(end)===after)return {start:caret,end,length:0}
  }
  let start=0,oldEnd=before.length,newEnd=after.length
  while(start<oldEnd && start<newEnd && before[start]===after[start])start++
  while(oldEnd>start && newEnd>start && before[oldEnd-1]===after[newEnd-1]){oldEnd--;newEnd--}
  if(start && /[\uD800-\uDBFF]/.test(before[start-1]))start--
  if(oldEnd<before.length && /[\uDC00-\uDFFF]/.test(before[oldEnd])){oldEnd++;newEnd++}
  return {start,end:oldEnd,length:newEnd-start}
}

export function replaceSpans(spans:TextSpan[],range:TextRange,length:number,insert?:Marks){
  const {start,end}=range,delta=length-end+start,result:TextSpan[]=[]
  const inherited=spans.find(s=>s.start<=start && (start<s.end || (start===end && start===s.end)))
  const style=insert ?? (inherited ? marks(inherited) : {})
  if(!insert)delete style.reference
  for(const s of spans)if(s.start<start)append(result,s.start,Math.min(start,s.end),marks(s))
  append(result,start,start+length,style)
  for(const s of spans)if(s.end>end)append(result,Math.max(s.start,end)+delta,s.end+delta,marks(s))
  return result
}

export function paragraphRange(body:string,range:TextRange){
  const last=Math.max(range.start,range.end-1)
  const end=body.indexOf('\n',last)
  return {start:range.start ? body.lastIndexOf('\n',range.start-1)+1 : 0,end:end<0?body.length:end}
}

export function sourceLabel(source:NativeSource|undefined){
  if(!source)return 'Unavailable reference'
  return source.kind==='attribute' ? source.value ?? '' : source.alias || source.name
}

export function sourceOption(source:NativeSource,catalog:NativeSource[]){
  if(source.kind==='file'){
    const names=[source.name]
    const visited=new Set<string>()
    let parent=source.parentId
    while(parent && !visited.has(parent)){
      visited.add(parent)
      const folder=catalog.find(s=>s.id===parent && s.kind==='folder')
      if(!folder)break
      names.push(folder.name)
      parent=folder.parentId
    }
    return 'File · '+names.reverse().join(' / ')
  }
  const entity=source.kind==='entity' ? source : catalog.find(s=>s.id===source.parentId)
  const domain=catalog.find(s=>s.id===entity?.domain)
  const path=[domain?.name,entity?.name,entity?.alias && entity.alias!==entity.name ? entity.alias : undefined].filter(Boolean)
  if(source.kind==='attribute')path.push(source.name,source.value)
  return (source.kind==='entity'?'Entity':'Attribute')+' · '+path.filter(Boolean).join(' / ')
}

export function referenceText(resolution:SourceResolution|undefined){
  if(resolution?.status==='missing')return 'Missing reference'
  if(resolution?.status!=='available')return 'Unavailable reference'
  return sourceLabel(resolution.source)
}

export function textLines(body:string,spans:TextSpan[],sources:SourceResolution[]){
  const catalog=new Map(sources.map(s=>[s.id,s]))
  let offset=0,number=0,index=0
  return body.split('\n').map(line=>{
    const end=offset+line.length
    const runs:{text:string;style:Marks;reference:boolean}[]=[]
    let position=offset
    while(index<spans.length && spans[index].end<=position)index++
    for(let i=index;i<spans.length && spans[i].start<end;i++){
      const span=spans[i],a=Math.max(position,span.start),b=Math.min(end,span.end)
      if(a>position)runs.push({text:body.slice(position,a),style:{},reference:false})
      if(b>a)runs.push({text:span.reference ? referenceText(catalog.get(span.reference)) : body.slice(a,b),style:marks(span),reference:!!span.reference})
      position=b
    }
    if(position<end)runs.push({text:body.slice(position,end),style:{},reference:false})
    const paragraph=runs.find(run=>run.style.list)?.style.list
    number=paragraph==='number' ? number+1 : 0
    offset=end+1
    return {runs,align:runs.find(run=>run.style.align)?.style.align,marker:number ? number+'. ' : paragraph==='bullet' ? '• ' : ''}
  })
}
