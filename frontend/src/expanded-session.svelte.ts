import {RequestError} from './api'
import type {FocusAPIv1,FocusDetail,FocusScope} from './focus-contract'

// One transient viewer, pinned independently of the Workspace selection.
export class ExpandedSession {
  readonly focusId:string
  readonly workspaceId:string
  private readonly referenceElementId:string
  detail=$state.raw<FocusDetail>()!
  status=$state<'loading'|'ready'|'unavailable'|'gone'>('loading')
  selectedElementId=$state('')
  selectedItemId=$state('')
  version=0

  constructor(initial:FocusDetail,elementId='',itemId=''){
    this.referenceElementId=elementId
    this.focusId=initial.focus.id
    this.workspaceId=initial.focus.workspaceId
    this.detail=initial
    this.selectedItemId=itemId
    this.selectedElementId=elementId || initial.elements[0]?.id || ''
  }

  accept(row:FocusDetail){
    if(row.focus.id!==this.focusId || row.focus.workspaceId!==this.workspaceId || this.status==='gone')return
    this.version++
    if(row.focus.revision>=this.detail.focus.revision){
      this.detail=row
      const pinned=this.referenceElementId && this.selectedElementId===this.referenceElementId
      if(!pinned && !row.elements.some(e=>e.id===this.selectedElementId)){
        this.selectedElementId=row.elements[0]?.id ?? ''
        this.selectedItemId=''
      }
    }
    this.status='ready'
  }

  async read(api:Pick<FocusAPIv1,'detail'>,scope:FocusScope,current:()=>boolean,expired:()=>void){
    const read=++this.version
    this.status='loading'
    try{
      const row=await api.detail(scope,this.focusId)
      if(read!==this.version || !current())return
      if(row.focus.id===this.focusId && row.focus.workspaceId===this.workspaceId)this.accept(row)
      else this.status='unavailable'
    }catch(error){
      if(read!==this.version || !current())return
      if(error instanceof RequestError && error.status===401){expired();return}
      this.status=error instanceof RequestError && error.status===404 && error.message==='focus_not_found' ? 'gone' : 'unavailable'
    }
  }
}
