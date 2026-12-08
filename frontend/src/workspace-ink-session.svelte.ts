import {workspaceInk,RequestError,type WorkspaceInk,type InkAction} from './api'
import type {FocusScope} from './focus-contract'
import type {InkMark} from './workspace-ink'

// One session owns one Workspace. Spatial marks can queue without waiting for IDs.
// Erase and history commands operate only on an acknowledged layer.
function writeFailure(error:unknown){
  if(error instanceof RequestError){
    if(error.status===413)return error.message==='annotation_capacity'
      ? 'Workspace drawing capacity reached. Erase unused marks or shorten the stroke.'
      : 'This drawing gesture is too large. Try a shorter gesture.'
    if(error.status===409 || error.status===404)return 'The Workspace drawings changed. Review them before trying again.'
    if(error.status>=400 && error.status<500)return 'The drawing change was rejected. Review the gesture before trying again.'
  }
  return 'The save could not be confirmed. Review the Workspace before trying again.'
}
export const maxQueuedMarks=32
export class InkSession{
  layer=$state.raw<WorkspaceInk>()
  queued=$state.raw<InkMark[]>([])
  erasing=$state.raw<ReadonlySet<string>>(new Set())
  busy=$state(false)
  ready=$state(false)
  epoch=$state(0)
  notice=$state('')
  private live=true
  private pending?:Promise<boolean>
  private writing=false
  constructor(private scope:FocusScope,private expired:()=>void,private api=workspaceInk){}
  dispose(){this.live=false}
  async finish(){return this.writing ? (await this.pending)===true : true}
  private accept(layer:WorkspaceInk){
    if(!this.live)return
    if(layer.workspaceId!==this.scope.workspaceId)throw new Error('Workspace changed')
    this.layer={...layer,entries:layer.entries ?? []}
    this.ready=true
  }
  private async read(){
    this.epoch++
    try{this.accept(await this.api.read(this.scope));return this.live}
    catch(error){
      if(this.live){
        this.ready=false;this.notice='Workspace drawings unavailable. Reload to continue.'
        if(error instanceof RequestError && error.status===401)this.expired()
      }
      return false
    }
  }
  private run(write:boolean,operation:()=>Promise<boolean>){
    this.busy=true;this.writing=write;this.notice=''
    this.pending=operation().finally(()=>{this.busy=false;this.writing=false;this.pending=undefined})
    return this.pending
  }
  refresh(){
    if(!this.live || this.busy)return this.pending
    return this.run(false,()=>this.read())
  }
  private async send(revision:number,command:InkAction){
    try{this.accept(await this.api.change(this.scope,revision,command));return this.live}
    catch(error){
      if(!this.live)return false
      const unsent=Math.max(0,this.queued.length-1)
      this.ready=false;this.queued=[]
      if(error instanceof RequestError && error.status===401){this.expired();return false}
      const refreshed=await this.read()
      if(this.live)this.notice=writeFailure(error)+' '+(refreshed?'Drawings reloaded.':this.notice)+
        (unsent?' Marks still to redraw: '+unsent+'.':'')
      return false
    }
  }
  get full(){return this.queued.length>=maxQueuedMarks}
  canDraw(){return this.live && this.ready && !this.full && (!this.busy || this.queued.length>0)}
  draw(epoch:number,mark:InkMark){
    if(epoch!==this.epoch || !this.layer || !this.canDraw())return
    this.queued=[...this.queued,mark]
    if(this.pending)return this.pending
    return this.run(true,async()=>{
      while(this.live && this.queued.length && this.layer){
        const {rect,draw}=this.queued[0]
        if(!await this.send(this.layer.revision,{action:'draw',rect,draw}))return false
        this.queued=this.queued.slice(1)
      }
      return this.live
    })
  }
  change(revision:number,command:Exclude<InkAction,{action:'draw'}>){
    if(!this.live || !this.ready || this.busy || revision!==this.layer?.revision)return
    return this.run(true,async()=>{
      if(command.action==='erase')this.erasing=new Set(command.ids)
      try{return await this.send(revision,command)}finally{this.erasing=new Set()}
    })
  }
}
