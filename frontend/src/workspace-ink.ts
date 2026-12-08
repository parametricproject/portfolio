import type {WorkspaceAnnotation,InkAction} from './api'
import type {DrawContent} from './focus-contract'
import type {Point} from './element-geometry'
import {MarkCapture,arrowHead} from './visual-geometry.ts'
import {canvasHeight} from './viewport.ts'

export type InkTool='navigate'|'erase'|DrawContent['kind']
export type InkMark=Pick<WorkspaceAnnotation,'rect'|'draw'>
export interface InkProjection {start:number;offset:number;scale:number;width:number}

// The visible layer starts at the native scroll offset within the rebased surface.
// Its DOM bounds already include vertical camera translation.
export function inkPoint(client:Point,layer:Pick<DOMRect,'left'|'top'>,projection:InkProjection):Point{
  return {
    x:Math.max(0,Math.min(Number.MAX_SAFE_INTEGER,(client.x-layer.left+projection.start+projection.offset)/projection.scale)),
    y:Math.max(0,Math.min(canvasHeight,(client.y-layer.top)/projection.scale))
  }
}
export function inkLeft(x:number,p:InkProjection){return x*p.scale-p.start-p.offset}
export function inkVisible({rect,draw}:InkMark,p:InkProjection){
  const pad=draw.width*(draw.kind==='arrow'?4:1)+8
  return inkLeft(rect.x-pad,p)<p.width && inkLeft(rect.x+rect.width+pad,p)>0
}

export class BoardStroke{
  private capture:MarkCapture
  private origin:Point
  private style:DrawContent
  private start:Point
  constructor(id:number,revision:number,style:DrawContent,start:Point){
    this.style={...style};this.start=start
    this.origin={x:Math.min(Number.MAX_SAFE_INTEGER-1,Math.floor(start.x)),y:Math.min(canvasHeight-1,Math.floor(start.y))}
    this.capture=new MarkCapture(id,revision,style,this.local(start))
  }
  private local(p:Point){return {x:p.x-this.origin.x,y:p.y-this.origin.y}}
  update(id:number,point:Point):InkMark|undefined{
    const mark=this.capture.update(id,this.local(point))
    if(!mark || !('draw' in mark)){
      if(id!==this.capture.id || this.style.kind!=='freehand')return
      const p=this.local(this.start)
      return {rect:{...this.origin,width:1,height:1},draw:{...this.style,points:[p,p]}}
    }
    const rect={...mark.rect,x:mark.rect.x+this.origin.x,y:mark.rect.y+this.origin.y}
    // Reserve a one-unit box for a stroke exactly on the bottom or right edge.
    const dx=rect.x===Number.MAX_SAFE_INTEGER?1:0,dy=rect.y===canvasHeight?1:0
    if(dx || dy)return {rect:{...rect,x:rect.x-dx,y:rect.y-dy},draw:{...mark.draw,
      points:mark.draw.points.map(p=>({x:p.x+dx,y:p.y+dy}))}}
    return {rect,draw:mark.draw}
  }
}

function cross(a:Point,b:Point,p:Point){return (b.x-a.x)*(p.y-a.y)-(b.y-a.y)*(p.x-a.x)}
function distance(p:Point,a:Point,b:Point){
  const dx=b.x-a.x,dy=b.y-a.y
  const t=Math.max(0,Math.min(1,((p.x-a.x)*dx+(p.y-a.y)*dy)/(dx*dx+dy*dy || 1)))
  return Math.hypot(p.x-a.x-t*dx,p.y-a.y-t*dy)
}
function swept(a:Point,b:Point,c:Point,d:Point,r:number){
  if(Math.max(a.x,b.x)+r<Math.min(c.x,d.x) || Math.max(c.x,d.x)+r<Math.min(a.x,b.x) ||
     Math.max(a.y,b.y)+r<Math.min(c.y,d.y) || Math.max(c.y,d.y)+r<Math.min(a.y,b.y))return false
  if(cross(a,b,c)*cross(a,b,d)<0 && cross(c,d,a)*cross(c,d,b)<0)return true
  return Math.min(distance(a,c,d),distance(b,c,d),distance(c,a,b),distance(d,a,b))<=r
}
function inside(p:Point,polygon:Point[]){
  let hit=false
  for(let i=0,j=polygon.length-1;i<polygon.length;j=i++){
    const a=polygon[i],b=polygon[j]
    if((a.y>p.y)!==(b.y>p.y) && p.x<(b.x-a.x)*(p.y-a.y)/(b.y-a.y)+a.x)hit=!hit
  }
  return hit
}
function polygonHit(a:Point,b:Point,polygon:Point[],filled:boolean,radius:number){
  return filled && inside(a,polygon) || polygon.some((p,i)=>swept(a,b,p,polygon[(i+1)%polygon.length],radius))
}

export function eraseHit({rect,draw}:InkMark,from:Point,to:Point,radius:number){
  const {width:w,height:h}=rect,stroke=radius+draw.width/2
  const a={x:from.x-rect.x,y:from.y-rect.y},b={x:to.x-rect.x,y:to.y-rect.y}
  const pad=draw.kind==='arrow'?radius+Math.max(8,4*draw.width):stroke
  if(Math.max(a.x,b.x)<-pad || Math.min(a.x,b.x)>w+pad || Math.max(a.y,b.y)<-pad || Math.min(a.y,b.y)>h+pad)return false
  if(draw.kind==='rectangle')return polygonHit(a,b,[{x:0,y:0},{x:w,y:0},{x:w,y:h},{x:0,y:h}],!!draw.fill,stroke)
  if(draw.kind==='ellipse'){
    if(draw.fill && ((a.x-w/2)/(w/2))**2+((a.y-h/2)/(h/2))**2<=1)return true
    const point=(angle:number)=>({x:w*(1+Math.cos(angle))/2,y:h*(1+Math.sin(angle))/2})
    const tolerance=Math.min(.25,radius/8)
    // Quadrant arcs are monotone on each axis. Cull distant arcs before refining
    // their chord using the intersection of the endpoint tangents as an error bound.
    function arc(start:number,end:number,p:Point,q:Point,depth:number):boolean{
      const pad=stroke+tolerance
      if(Math.max(a.x,b.x)+pad<Math.min(p.x,q.x) || Math.min(a.x,b.x)-pad>Math.max(p.x,q.x) ||
         Math.max(a.y,b.y)+pad<Math.min(p.y,q.y) || Math.min(a.y,b.y)-pad>Math.max(p.y,q.y))return false
      const mid=(start+end)/2,scale=1/Math.cos((end-start)/2)
      const control={x:w*(1+Math.cos(mid)*scale)/2,y:h*(1+Math.sin(mid)*scale)/2}
      if(depth>=24 || distance(control,p,q)<=tolerance)return swept(a,b,p,q,stroke+tolerance)
      const m=point(mid)
      return arc(start,mid,p,m,depth+1) || arc(mid,end,m,q,depth+1)
    }
    for(let i=0;i<4;i++){
      const start=i*Math.PI/2,end=(i+1)*Math.PI/2
      if(arc(start,end,point(start),point(end),0))return true
    }
    return false
  }
  const points=draw.points.map(p=>({x:p.x*w,y:p.y*h}))
  if(points.some((p,i)=>i>0 && swept(a,b,points[i-1],p,stroke)))return true
  return draw.kind==='arrow' && polygonHit(a,b,arrowHead(points,draw.width),true,radius)
}

export class EraserSweep{
  readonly ids=new Set<string>()
  overflow=false
  private entries:WorkspaceAnnotation[]
  private radius:number
  private last:Point
  constructor(entries:WorkspaceAnnotation[],start:Point,radius:number){
    this.entries=entries;this.last=start;this.radius=radius;this.update(start)
  }
  update(point:Point){
    if(this.overflow)return
    for(const entry of this.entries){
      if(!this.ids.has(entry.id) && eraseHit(entry,this.last,point,this.radius)){
        if(this.ids.size===256){this.overflow=true;break}
        this.ids.add(entry.id)
      }
    }
    this.last=point
  }
  command():Extract<InkAction,{action:'erase'}>|undefined{
    if(!this.overflow && this.ids.size)return {action:'erase',ids:[...this.ids]}
  }
}
