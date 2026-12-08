import {validSheetSize} from './sheet-grid.ts'
import type {ElementOperation,LogicalRect,ElementRecord,ImageElement} from './focus-contract'

export function rotatedBounds(rect:LogicalRect,degrees=0):LogicalRect{
  if(!(degrees%360))return rect
  const angle=degrees*Math.PI/180
  const width=Math.abs(rect.width*Math.cos(angle))+Math.abs(rect.height*Math.sin(angle))
  const height=Math.abs(rect.width*Math.sin(angle))+Math.abs(rect.height*Math.cos(angle))
  return {x:rect.x+(rect.width-width)/2,y:rect.y+(rect.height-height)/2,width,height}
}

export function selectedElements(rows:ElementRecord[],ids:string[]){
  const selection=new Set(ids)
  const groups=new Set(rows.filter(e=>selection.has(e.id) && e.groupId).map(e=>e.groupId))
  return rows.filter(e=>selection.has(e.id) || (!!e.groupId && groups.has(e.groupId)))
}

export function taskAllowed(action:ElementOperation['action'],rows:ElementRecord[],ids:string[]){
  if(action==='create')return true
  const targets=selectedElements(rows,ids)
  if(!targets.length)return false
  if(action==='unlock')return targets.some(row=>row.locked)
  if(targets.some(row=>row.locked))return false
  const units=new Set(targets.map(row=>row.groupId || row.id)).size
  switch(action){
    case 'resize':case 'rotate':return targets.length===1 && !targets[0].groupId
    case 'group':return units>=2
    case 'ungroup':return targets.some(row=>row.groupId)
    case 'align':return units>=2
    default:return true
  }
}

export type Grip='move'|'resize'|'rotate'
export interface Point{x:number;y:number}
type PlacementPointer=Pick<PointerEvent,'pointerId'|'clientX'|'clientY'>
export function placementAction(press:PlacementPointer|undefined,event:PlacementPointer & {type:string}){
  if(!press || press.pointerId!==event.pointerId)return 'ignore'
  if(event.type==='pointercancel' || event.type==='lostpointercapture')return 'cancel'
  if(Math.hypot(event.clientX-press.clientX,event.clientY-press.clientY)>=5)return 'drag'
  return event.type==='pointerup' ? 'place' : 'preview'
}

export function validTableSize(rows:number,columns:number){
  return [rows,columns].every(value=>Number.isInteger(value) && value>=1 && value<=32)
}

export function tableInsertion(x:number,y:number,rowCount:number,columnCount:number,type:'wb03.table'|'wb05.spreadsheet'='wb03.table'):ElementOperation|undefined{
  if(!(type==='wb03.table'?validTableSize(rowCount,columnCount):validSheetSize(rowCount,columnCount)) || !Number.isFinite(x) || !Number.isFinite(y))return
  const coordinate=(value:number)=>Math.max(-(2**20),Math.min(2**20,Math.round(value)))
  return {action:'create',type,x:coordinate(x),y:coordinate(y),rowCount,columnCount}
}

export function drawnTextRectangle(start:Point,end:Point):LogicalRect{
  const x=Math.round(start.x),y=Math.round(start.y),toX=Math.round(end.x),toY=Math.round(end.y)
  return {x:Math.min(x,toX),y:Math.min(y,toY),width:Math.abs(x-toX),height:Math.abs(y-toY)}
}

export function legalTextRectangle(rect:LogicalRect){
  const limit=2**20
  return Object.values(rect).every(Number.isSafeInteger) && Math.abs(rect.x)<=limit && Math.abs(rect.y)<=limit &&
    rect.width>=1 && rect.width<=limit && rect.height>=1 && rect.height<=limit
}

export function gestureOperation(grip:Grip,row:ElementRecord,ids:string[],from:Point,to:Point):ElementOperation|undefined{
  const dx=to.x-from.x,dy=to.y-from.y
  if(grip==='move'){
    const x=Math.round(dx),y=Math.round(dy)
    return x || y ? {action:'move',ids,dx:x,dy:y} : undefined
  }
  const r=row.rect,cx=r.x+r.width/2,cy=r.y+r.height/2
  if(grip==='rotate'){
    const degrees=Math.round((Math.atan2(to.y-cy,to.x-cx)-Math.atan2(from.y-cy,from.x-cx))*180/Math.PI)
    return degrees%360 ? {action:'rotate',ids,degrees:((degrees+540)%360)-180} : undefined
  }
  const a=(row.rotation ?? 0)*Math.PI/180,c=Math.cos(a),s=Math.sin(a)
  const localX=c*dx+s*dy,localY=-s*dx+c*dy
  let width=Math.max(1,Math.round(r.width+localX)),height=Math.max(1,Math.round(r.height+localY))
  if(row.type==='wb06.image' && (row as ImageElement).image.aspect){
    const scale=Math.max(0,1+(localX*r.width+localY*r.height)/(r.width*r.width+r.height*r.height))
    width=Math.max(1,Math.round(r.width*scale));height=Math.max(1,Math.round(r.height*scale))
  }
  if(width===r.width && height===r.height)return
  const dw=width-r.width,dh=height-r.height
  return {action:'resize',ids,rect:{x:Math.round(r.x+(dw*c-dh*s-dw)/2),y:Math.round(r.y+(dw*s+dh*c-dh)/2),width,height}}
}

export function previewElement<T extends ElementRecord>(row:T,targets:string[],operation:ElementOperation|undefined){
  if(!operation || !targets.includes(row.id))return row
  switch(operation.action){
    case 'move':return {...row,rect:{...row.rect,x:row.rect.x+operation.dx,y:row.rect.y+operation.dy}}
    case 'rotate':return {...row,rotation:(row.rotation ?? 0)+operation.degrees}
    case 'resize':return {...row,rect:operation.rect}
    default:return row
  }
}
