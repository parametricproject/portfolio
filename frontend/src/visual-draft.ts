import type {DrawElement,ImageElement,DrawContent,ImageContent,VisualChange} from './focus-contract'
import {isConnector,strokePointLimit} from './visual-geometry.ts'
export type VisualValue={draw:DrawContent}|{image:ImageContent}
export interface VisualDraft{
  type:DrawElement['type']|ImageElement['type'];focusId:string;elementId:string;revision:number;missing:boolean
  visual:VisualValue;saved:VisualValue;conflict?:{visual:VisualValue;revision:number}
}
export function copyVisual(value:VisualValue):VisualValue{
  if('image' in value){
    const {sourceId,crop:{x,y,width,height},fit,opacity,aspect}=value.image
    return {image:{sourceId,crop:{x,y,width,height},fit,opacity,aspect}}
  }
  const {kind,points,stroke,width,dashed,fill,opacity,start,end}=value.draw
  return {draw:{kind,points:(points ?? []).map(({x,y})=>({x,y})),stroke,width,dashed,fill:fill || '',opacity,
    ...(start?{start:{targetId:start.targetId,x:start.x,y:start.y}}:{}),...(end?{end:{targetId:end.targetId,x:end.x,y:end.y}}:{})}}
}
export function visualDraft(focusId:string,row:DrawElement|ImageElement):VisualDraft{
  return {focusId,elementId:row.id,type:row.type,revision:row.contentRevision,missing:false,visual:copyVisual(row),saved:copyVisual(row)}
}
export function visualIssue(value:VisualValue){
  const content='draw' in value?value.draw:value.image
  if(!Number.isFinite(content.opacity) || content.opacity<0 || content.opacity>1)return 'Choose an opacity from 0 to 1.'
  if('draw' in value){
    const d=value.draw
    if(!Number.isFinite(d.width)||d.width<1||d.width>64)return 'Choose a stroke width from 1 to 64.'
    if(!/^#[\da-f]{6}$/i.test(d.stroke) || d.fill && !/^#[\da-f]{6}$/i.test(d.fill))return 'Choose a valid color.'
    if(d.kind==='freehand' && (d.points.length<2 || d.points.length>strokePointLimit))return 'Use 2 to 2,048 stroke points.'
    if(isConnector(d) && d.points.length!==2)return 'Place both endpoints.'
    if(!isConnector(d) && d.points.some(p=>p.x<0 || p.x>1 || p.y<0 || p.y>1))return 'Keep each stroke point inside its drawing.'
    for(const p of [...d.points,d.start,d.end])if(p && (!Number.isFinite(p.x)||!Number.isFinite(p.y)))return 'Enter finite point coordinates.'
    for(const a of [d.start,d.end])if(a && (a.x<0||a.y<0||a.x>1||a.y>1))return 'Choose an anchor inside the target.'
  }else{
    const c=value.image.crop
    if(!value.image.sourceId || ![c.x,c.y,c.width,c.height].every(Number.isFinite) || c.x<0 || c.y<0 || c.width<=0 || c.height<=0 || c.x+c.width>1+1e-12 || c.y+c.height>1+1e-12)return 'Choose a nonempty crop inside the image.'
  }
  return ''
}
export function visualChange(d:VisualDraft):VisualChange{
  return {focusId:d.focusId,elementId:d.elementId,contentRevision:d.revision,...copyVisual(d.visual)}
}
