import type {Viewport} from './api'
import {boundKey,keyAction} from './navigation.ts'

export const canvasHeight = 1080
export const maxOrigin = 2 ** 40
export type Pose=Omit<Viewport,'revision'>
export type Edge='left'|'right'|'top'|'bottom'|'near'|'far'
export const minimumScale=(height:number)=>height/canvasHeight
export const maximumScale=(height:number)=>4*minimumScale(height)
const clamp=(value:number,low:number,high:number)=>Math.min(high,Math.max(low,value))

// A placed interval must fit inside its parent. A Focus rectangle can use
// this same operation on its axes, keeping the unaffected axis intact.
export function fitAxis(origin:number,extent:number,limit:number){
  const span=clamp(extent,0,limit)
  const last=Math.floor(limit-span)
  return {value:clamp(Math.round(origin),0,last),span,edge:origin<0?-1:origin>last?1:0}
}

export function fitView(x:number,y:number,requested:number,height:number){
  const zoom=clamp(requested,minimumScale(height),maximumScale(height))
  const horizontal=fitAxis(x,0,maxOrigin)
  const vertical=fitAxis(y,height/zoom,canvasHeight)
  const edges:Edge[]=[]
  if(requested!==zoom)edges.push(requested<zoom?'far':'near')
  if(horizontal.edge)edges.push(horizontal.edge<0?'left':'right')
  // Origins are whole logical units. Less than one free unit leaves Y fixed.
  if(vertical.edge && canvasHeight-vertical.span>=1)edges.push(vertical.edge<0?'top':'bottom')
  return {pose:{x:horizontal.value,y:vertical.value,zoom,height},edges,verticalClamped:vertical.edge!==0}
}

export function restored(view:Pose,height:number){
  const scale=view.height===0 ? minimumScale(height)*view.zoom/100 : view.zoom
  return fitView(view.x,view.y,scale,height).pose
}

// View may need a different legal camera to fill its taller scrollport.
// Restore the Build camera on return unless the consumer navigates in View.
export class ModeViewport {
  private wasBuild=true
  private buildPose?:Pose

  fit(pose:Pose,height:number,build:boolean,freshSnapshot=false){
    if(freshSnapshot)this.buildPose=undefined
    if(!build && (this.wasBuild || freshSnapshot))this.buildPose={...pose}
    const next=restored(build && this.buildPose ? this.buildPose : pose,height)
    this.wasBuild=build
    if(build)this.buildPose=undefined
    return next
  }
  get temporary(){return this.buildPose!==undefined}
  navigated(){this.buildPose=undefined}
}

export function zoomAt(view:Pose,next:number,px:number,py:number){
  const scale=clamp(next,minimumScale(view.height),maximumScale(view.height))
  const shift=1/view.zoom-1/scale
  return fitView(view.x+px*shift,view.y+py*shift,next,view.height)
}

export function dragView(view:Pose,dx:number,dy:number){
  return fitView(view.x-dx/view.zoom,view.y-dy/view.zoom,view.zoom,view.height)
}

export function wheelFactor(delta:number,mode:number,height:number){
  const pixels=delta*(mode===1?16:mode===2?height:1)
  return Math.exp(-clamp(pixels,-160,160)/500)
}

export function canvasKey(event:KeyboardEvent,bindings:Record<string,string>){
  if(event.defaultPrevented || event.isComposing || event.ctrlKey || event.metaKey || event.altKey)return
  if(event.key==='+')return 'closer'
  if(event.key==='-')return 'farther'
  const key=boundKey(event.key,bindings)
  if(keyAction(event,false,false,false,key)==='move')return key
}

// Presentation-only rebound. Every intermediate frame also fits the Workspace.
export function rebound(view:Pose,edges:Edge[],pulse:number){
  const distance=7*pulse/view.zoom
  const x=view.x+distance*(Number(edges.includes('left'))-Number(edges.includes('right')))
  const y=view.y+distance*(Number(edges.includes('top'))-Number(edges.includes('bottom')))
  const zoom=view.zoom*(1+0.02*pulse*(Number(edges.includes('far'))-Number(edges.includes('near'))))
  return fitView(x,y,zoom,view.height).pose
}

// Keep the native scroll surface inside browser layout limits. At ordinary
// distances its left end is the real origin. Farther right, rebase locally.
export function scrollWindow(x:number, scale:number, width:number) {
  const block = Math.max(4096, 2 * width)
  const pixel = x * scale
  const start = Math.max(0, (Math.floor(pixel / (16 * block)) - 1) * 16 * block)
  const end = Math.min(maxOrigin * scale, (Math.floor(pixel / block) + 2) * block)
  return {start, width:width + end - start, offset:pixel - start}
}

// Coalesce movement while a write is in flight. A failed write stops the
// chain; reloading supplies the authoritative revision before further edits.
export class ViewportWriter {
  private confirmed:Viewport
  private target:Pose
  private running?:Promise<void>
  private failed=false
  private write:(view:Viewport)=>Promise<Viewport>
  constructor(initial:Viewport, write:(view:Viewport)=>Promise<Viewport>) {
    this.write=write
    this.confirmed=initial
    this.target=initial
  }
  adopt(snapshot:Viewport){
    if(this.running || this.failed || snapshot.revision<=this.confirmed.revision)return false
    this.confirmed=this.target=snapshot
    return true
  }
  move(pose:Pose){
    this.target=pose
    return this.flush()
  }
  flush():Promise<void>{
    if(this.running)return this.running
    if(this.failed)return Promise.reject(new Error('Reload the saved viewport'))
    if(this.settled())return Promise.resolve()
    this.running=this.drain()
    return this.running
  }
  private settled(){
    const a=this.confirmed,b=this.target
    return a.x===b.x && a.y===b.y && a.zoom===b.zoom && a.height===b.height
  }
  private async drain(){
    try{
      while(!this.settled()){
        this.confirmed=await this.write({...this.target,revision:this.confirmed.revision})
      }
    }catch(error){this.failed=true;throw error}
    finally{this.running=undefined}
  }
}
