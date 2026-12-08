import {ProjectDraftStore,sameDraftInput,UnreadableDrafts,ChangedDraft,type RecoveryLabel,type DraftOwner,type ProjectStorageFactory,type ProjectInputRecord} from './project-drafts.ts'

export class ProjectDraftSession {
  private entries=$state.raw<ProjectInputRecord[]>([])
  records=$derived(this.entries.filter(row=>row.kind!=='genesis' && row.kind!=='draw-placement'))
  placements=$derived(this.entries.filter(row=>row.kind==='draw-placement'))
  genesis=$derived(this.entries.filter(row=>row.kind==='genesis'))
  notice=$state('')
  unreadable=$state(false)
  private store?:ProjectDraftStore

  constructor(readonly owner:DraftOwner,storage?:ProjectStorageFactory,
      private labels?:(record:ProjectInputRecord)=>Omit<RecoveryLabel,'lastActivity'>|undefined){
    try{
      this.store=new ProjectDraftStore(storage ? storage(owner,'projects') : window.sessionStorage,owner,!!storage)
      this.entries=this.store.list()
    }catch(error){this.unreadable=error instanceof UnreadableDrafts;this.notice='Project draft storage is unavailable. Keep this tab open to retain your input.'}
  }
  private refresh(){
    const previous=new Map(this.entries.map(row=>[JSON.stringify(row),row]))
    this.entries=(this.store?.list() ?? []).map(row=>previous.get(JSON.stringify(row)) ?? row)
  }
  discardUnreadable(){
    try{
      this.store?.clearUnreadable()
      this.refresh()
      this.unreadable=false
      this.notice=''
    }catch{this.notice='Could not clear the unreadable draft storage.'}
  }
  save(record:ProjectInputRecord){
    try{
      if(!this.store)throw Error()
      const known=this.entries.find(entry=>this.store!.sameTarget(entry,record))
      if(known && sameDraftInput(known,record) && this.store.confirms(known)){
        this.notice=''
        return known
      }
      const label=this.labels?.(record)
      const next=label ? {...record,recoveryLabel:{...label,lastActivity:new Date().toISOString()}} : record
      this.store.save(next,{known})
      this.refresh()
      this.notice=''
      return next
    }catch(error){
      this.notice=error instanceof ChangedDraft ? error.message : 'Could not store the latest draft in this browser. Keep the editor open or copy your input.'
      return false
    }
  }
  discard(record:ProjectInputRecord){
    try{
      if(!this.store)throw Error()
      if(!this.store.remove(record)){
        this.refresh()
        this.notice='The retained input changed. Review the current draft before discarding it.'
        return false
      }
      this.refresh()
      this.notice=''
      return true
    }catch{
      this.notice='Could not clear the retained draft. Retry before closing the tab.'
      return false
    }
  }
}
