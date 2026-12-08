import type {DrawContent,DrawAnchor,ImageContent,ElementRecord,LogicalRect} from './focus-contract'
import {rotatedBounds,legalTextRectangle,type Point} from './element-geometry.ts'

type Pose=Pick<ElementRecord,'rect'|'rotation'>
export type Mark=Pose & {draw:DrawContent}
export type VisualPlacement={rect:LogicalRect;draw:DrawContent}|{rect:LogicalRect;image:ImageContent}
export const wholeCrop=()=>({x:0,y:0,width:1,height:1})
export const newImage=(sourceId:string):ImageContent=>({sourceId,crop:wholeCrop(),fit:'contain',opacity:1,aspect:true})
export const newDraw=(kind:DrawContent['kind']='line'):DrawContent=>({kind,points:[],stroke:'#254236',width:3,dashed:false,fill:'',opacity:1})
export const isConnector=(draw:DrawContent)=>draw.kind==='line' || draw.kind==='arrow'
const clamp=(n:number,lo:number,hi:number)=>Math.max(lo,Math.min(hi,n))

function rotate(p:Point,angle:number):Point{
  const a=angle*Math.PI/180,c=Math.cos(a),s=Math.sin(a)
  return {x:p.x*c-p.y*s,y:p.x*s+p.y*c}
}
export function worldPoint({rect:r,rotation}:Pose,p:Point):Point{
  const v=rotate({x:(p.x-.5)*r.width,y:(p.y-.5)*r.height},rotation ?? 0)
  return {x:r.x+r.width/2+v.x,y:r.y+r.height/2+v.y}
}
export function localPoint({rect:r,rotation}:Pose,p:Point):Point{
  const v=rotate({x:p.x-r.x-r.width/2,y:p.y-r.y-r.height/2},-(rotation ?? 0))
  return {x:.5+v.x/r.width,y:.5+v.y/r.height}
}
export function drawPoints(mark:Mark,rows:ElementRecord[]){
  const d=mark.draw
  const resolve=(anchor:DrawAnchor|undefined,base:Point)=>{
    const target=anchor && rows.find(row=>row.id===anchor.targetId)
    return target && anchor ? localPoint(mark,worldPoint(target,anchor)) : base
  }
  return (d.points ?? []).map((p,i)=>{
    const n=i===0 ? resolve(d.start,p) : i===d.points.length-1 ? resolve(d.end,p) : p
    return {x:n.x*mark.rect.width,y:n.y*mark.rect.height}
  })
}
export function arrowHead(points:Point[],width:number){
  if(points.length<2)return []
  const [a,b]=points.slice(-2),length=Math.hypot(b.x-a.x,b.y-a.y)
  if(!length)return []
  const dx=(b.x-a.x)/length,dy=(b.y-a.y)/length
  const depth=Math.min(length,Math.max(8,4*width)),half=depth/2
  return [b,{x:b.x-depth*dx-half*dy,y:b.y-depth*dy+half*dx},{x:b.x-depth*dx+half*dy,y:b.y-depth*dy-half*dx}]
}
function bounds(points:Point[]){
  let left=Infinity,top=Infinity,right=-Infinity,bottom=-Infinity
  for(const p of points){left=Math.min(left,p.x);right=Math.max(right,p.x);top=Math.min(top,p.y);bottom=Math.max(bottom,p.y)}
  return {x:left,y:top,width:right-left,height:bottom-top}
}
export function visualBounds(row:ElementRecord,rows:ElementRecord[]):LogicalRect{
  const box=rotatedBounds(row.rect,row.rotation)
  if(!('draw' in row))return box
  const mark=row as ElementRecord & Mark,d=mark.draw
  let b=box
  if(d.kind==='ellipse'){
    const a=(row.rotation ?? 0)*Math.PI/180,c=Math.cos(a),s=Math.sin(a),r=row.rect
    const w=Math.hypot(r.width*c,r.height*s),h=Math.hypot(r.width*s,r.height*c)
    b={x:r.x+(r.width-w)/2,y:r.y+(r.height-h)/2,width:w,height:h}
  }else if(d.points?.length){
    const pts=drawPoints(mark,rows)
    const project=(p:Point)=>worldPoint(mark,{x:p.x/mark.rect.width,y:p.y/mark.rect.height})
    b=bounds(pts.map(project))
    if(d.kind==='arrow'){
      const pad=d.width/2
      return bounds([{x:b.x-pad,y:b.y-pad},{x:b.x+b.width+pad,y:b.y+b.height+pad},...arrowHead(pts,d.width).map(project)])
    }
  }
  const pad=d.width/2
  return {x:b.x-pad,y:b.y-pad,width:b.width+2*pad,height:b.height+2*pad}
}
// Bound the capture buffer and retain both endpoints of a long stroke. Samples stay in
// chronological order, including the current pointer, as the consumer keeps drawing.
export const strokePointLimit=2048
export function sampleStroke(points:Point[],next:Point){
  if(points.length<strokePointLimit)return [...points,next]
  return [...points.filter((_,i)=>i%2===0),points[points.length-1],next]
}
export function makeMark(style:DrawContent,samples:Point[]):VisualPlacement|undefined{
  if(samples.length<2 || !samples.every(p=>Number.isFinite(p.x)&&Number.isFinite(p.y)))return
  const pts=style.kind==='freehand'?samples:[samples[0],samples.at(-1)!]
  const b=bounds(pts)
  if(Math.max(b.width,b.height)<1)return
  const x=Math.floor(b.x),y=Math.floor(b.y)
  const rect={x,y,width:Math.max(1,Math.ceil(b.x+b.width)-x),height:Math.max(1,Math.ceil(b.y+b.height)-y)}
  if(!legalTextRectangle(rect))return
  return {rect,draw:{...style,points:style.kind==='rectangle'||style.kind==='ellipse'?[]:pts.map(p=>({x:(p.x-x)/rect.width,y:(p.y-y)/rect.height}))}}
}
// Own only the captured gesture. The caller owns pointer capture and the single
// create command delivered after a matching release.
export class MarkCapture{
  readonly id:number
  readonly revision:number
  private style:DrawContent
  private samples:Point[]
  constructor(id:number,revision:number,style:DrawContent,start:Point){
    this.id=id;this.revision=revision;this.style={...style};this.samples=[start]
  }
  update(id:number,point:Point){
    if(id!==this.id)return
    const previous=this.samples.at(-1)!
    if(previous.x!==point.x || previous.y!==point.y)
      this.samples=this.style.kind==='freehand'?sampleStroke(this.samples,point):[this.samples[0],point]
    return makeMark(this.style,this.samples)
  }
  release(id:number,revision:number,point:Point){
    return this.revision===revision?this.update(id,point):undefined
  }
}
export function cropCorner(crop:LogicalRect,p:Point,corner:string):LogicalRect{
  const inset=Math.min(.001,crop.width,crop.height),right=crop.x+crop.width,bottom=crop.y+crop.height
  const x=corner.includes('w')?clamp(p.x,0,right-inset):crop.x
  const y=corner.includes('n')?clamp(p.y,0,bottom-inset):crop.y
  return {x,y,width:(corner.includes('e')?clamp(p.x,x+inset,1):right)-x,height:(corner.includes('s')?clamp(p.y,y+inset,1):bottom)-y}
}
export function imageFrame(width:number,height:number,sourceWidth:number,sourceHeight:number,image:ImageContent){
  const w=image.crop.width*sourceWidth,h=image.crop.height*sourceHeight
  const scale=image.fit==='cover'?Math.max(width/w,height/h):Math.min(width/w,height/h)
  return {x:(width-w*scale)/2,y:(height-h*scale)/2,width:w*scale,height:h*scale}
}
export function placementDimensions(width:number,height:number){
  const scale=Math.min(1,480/width,320/height)
  return {width:Math.max(1,Math.round(width*scale)),height:Math.max(1,Math.round(height*scale))}
}
