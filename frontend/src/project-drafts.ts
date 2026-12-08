// Context-owned editing data. The shell supplies the identity after primary validation.
import type {EditorDraft} from './work-draft'
import type {FocusScope, FocusGenesis, NativeKind} from './focus-contract'
import {createFocusAttempt,GenesisAttempt} from './focus-genesis.ts'
import {workbenchNames} from './work-draft.ts'

export interface DraftOwner {contextId:string; profileId:string; generation:string}
type Json = null|boolean|number|string|Json[]|{[key:string]:Json}
type Edit = {path:string[]; value?:Json; length?:number}
export interface PriorFocus extends DraftOwner {projectId:string;workspaceId:string;focusId:string}
export function resumedFocusId(prior:PriorFocus,owner:DraftOwner|undefined,scope:FocusScope,rows:{id:string;workspaceId:string}[]){
  if(!owner || prior.contextId!==owner.contextId || prior.profileId!==owner.profileId || prior.generation!==owner.generation ||
    prior.projectId!==scope.projectId || prior.workspaceId!==scope.workspaceId)return
  return rows.find(row=>row.workspaceId===scope.workspaceId && row.id===prior.focusId)?.id
}

export interface RecoveryLabel {
  profileName:string
  projectName:string
  workspaceName:string
  focusName?:string
  lastActivity:string
}
interface RetainedInput extends DraftOwner {recoveryLabel?:RecoveryLabel}
export interface DraftRecord extends RetainedInput {
  version:1; projectId:string; workspaceId:string; focusId:string; elementId:string
  kind:NativeKind; revision:number; edits:Edit[]; unconfirmed?:true
}

export interface GenesisInput {
  workspaceId:string; body:string; chart:import('./calculation-contract').ChartContent
  chartControls?:import('./calculation-draft').ChartControls;drawStyle?:import('./focus-contract').DrawContent
  placement?:import('./visual-geometry').VisualPlacement; initialType?:NativeKind|'empty'
  rowCount:number; columnCount:number; origin?:{x:number;y:number}
}
export interface GenesisRecord extends RetainedInput,FocusScope {
  version:1; kind:'genesis'; revision:number; input:GenesisInput; command?:FocusGenesis
}
export interface DrawPlacementRecord extends RetainedInput {
  version:1;kind:'draw-placement';projectId:string;workspaceId:string;focusId:string;revision:number
  style:import('./focus-contract').DrawContent;rect:import('./focus-contract').LogicalRect
  submitted?:import('./visual-geometry').VisualPlacement
}
export type ProjectInputRecord=DraftRecord|GenesisRecord|DrawPlacementRecord

export function sameDraftInput(a:ProjectInputRecord,b:ProjectInputRecord){
  const {recoveryLabel:previousLabel,...previous}=a
  const {recoveryLabel:nextLabel,...next}=b
  return JSON.stringify(previous)===JSON.stringify(next)
}

export function recoveryDescription(record:ProjectInputRecord){
  const label=record.recoveryLabel
  if(!label)return 'Project '+record.projectId+' · Workspace '+record.workspaceId
  return [label.profileName,label.projectName,label.workspaceName,label.focusName,
    new Date(label.lastActivity).toLocaleString()].filter(Boolean).join(' · ')
}

export function genesisMatches(record:GenesisRecord,owner:DraftOwner,scope:FocusScope){
  return record.contextId===owner.contextId && record.profileId===owner.profileId && record.generation===owner.generation &&
    record.projectId===scope.projectId && record.workspaceId===scope.workspaceId &&
    record.environmentRevision===scope.environmentRevision && record.workspaceRevision===scope.workspaceRevision
}

// Restore only a native command derived from the recorded input. Stored JSON may
// contain extra properties, including properties that coincide with request scope.
export function recoverGenesisAttempt(record:GenesisRecord){
  const {command,input}=record
  if(!command)return undefined
  if(!input.initialType || !uuid.test(command.requestId) || !Number.isFinite(command.x) || !Number.isFinite(command.y))
    throw Error('Invalid retained Focus request.')
  const expected=createFocusAttempt(command.requestId,record.revision,input.body,input.origin ?? {x:command.x,y:command.y},
    input.initialType,input.rowCount,input.columnCount,input.placement,input.chart).command
  if(JSON.stringify(expected)!==JSON.stringify(command))throw Error('The retained Focus request differs from its input.')
  return new GenesisAttempt(expected,true)
}

const prefix='portfolio.project-drafts.v1/'
const limit=512*1024
const uuid=/^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/i
export function validOwner(owner:DraftOwner|undefined, profile:string):owner is DraftOwner {
  return !!owner && owner.profileId===profile && uuid.test(profile) && typeof owner.contextId==='string' && !!owner.contextId && owner.contextId.length<=256 &&
    typeof owner.generation==='string' && !!owner.generation && owner.generation.length<=256
}
function input(d:EditorDraft,saved:boolean):Record<string,unknown>{
  if(d.type==='wb08.text')return {body:saved?d.saved:d.body,spans:saved?d.savedSpans:d.spans}
  if('work' in d)return {work:saved?d.savedWork:d.work}
  if('structured' in d)return {controls:saved?{}:d.controls ?? {},structured:saved?d.saved:d.structured,convertedColumns:saved?[]:d.convertedColumns}
  if('visual' in d)return {visual:saved?d.saved:d.visual}
  if('chart' in d)return {controls:saved?{}:d.controls ?? {},chart:saved?d.saved:d.chart}
  return {controls:saved ? {} : d.controls ?? {},patch:saved?{cells:[],axes:[]}:d.patch}
}
// Only render current fields from the authenticated read. Persist just the user's changes.
export function currentDraftFields(base:EditorDraft){
  return input(base,true)
}
function changes(before:Json, after:Json, path:string[], edits:Edit[]){
  if(before===after)return
  if(before && after && typeof before==='object' && typeof after==='object' && Array.isArray(before)===Array.isArray(after)){
    if(Array.isArray(before) && Array.isArray(after) && before.length>after.length)edits.push({path,length:after.length})
    const prev=before as Record<string,Json>, next=after as Record<string,Json>
    for(const key of Object.keys(next)){
      const child=[...path,key]
      if(!Object.hasOwn(prev,key))edits.push({path:child,value:next[key]})
      else changes(prev[key],next[key],child,edits)
    }
    if(!Array.isArray(before))for(const key of Object.keys(prev))if(!Object.hasOwn(next,key))edits.push({path:[...path,key]})
  }else edits.push({path,value:after})
}
export function captureDraft(owner:DraftOwner,scope:FocusScope,draft:EditorDraft):DraftRecord{
  const edits:Edit[]=[]
  changes(JSON.parse(JSON.stringify(input(draft,true))),JSON.parse(JSON.stringify(input(draft,false))),[],edits)
  return {version:1,contextId:owner.contextId,profileId:owner.profileId,generation:owner.generation,
    projectId:scope.projectId,workspaceId:scope.workspaceId,focusId:draft.focusId,elementId:draft.elementId,
    kind:draft.type,revision:draft.revision,edits}
}

export function restoreDraft(record:DraftRecord,owner:DraftOwner,scope:FocusScope,base:EditorDraft):EditorDraft{
  if(record.version!==1 || record.contextId!==owner.contextId || record.profileId!==owner.profileId || record.generation!==owner.generation ||
    record.projectId!==scope.projectId || record.workspaceId!==scope.workspaceId || record.focusId!==base.focusId || record.elementId!==base.elementId ||
    record.kind!==base.type || record.revision!==base.revision || base.missing || base.conflict)throw Error('The saved target has changed. Review the retained input.')
  const fields=JSON.parse(JSON.stringify(input(base,true)))
  for(const edit of record.edits){
    if(!Array.isArray(edit.path) || !edit.path.length || !Object.hasOwn(fields,edit.path[0]) ||
      edit.path.some(k=>typeof k!=='string' || ['constructor','__proto__','prototype'].includes(k)))throw Error('Invalid draft field.')
    let parent=fields
    for(const key of edit.path.slice(0,-1)){
      if(!parent || typeof parent!=='object' || !Object.hasOwn(parent,key))throw Error('Invalid draft path.')
      parent=parent[key]
    }
    const key=edit.path.at(-1)!
    if(!parent || typeof parent!=='object' || (Array.isArray(parent) && (!/^(0|[1-9]\d*)$/.test(key) || Number(key)>parent.length)))throw Error('Invalid draft path.')
    if(edit.length!==undefined){
      if(!Array.isArray(parent[key]) || !Number.isSafeInteger(edit.length) || edit.length<0 || edit.length>parent[key].length)throw Error('Invalid draft list.')
      parent[key].length=edit.length
    }else if(Object.hasOwn(edit,'value')){
      if(Object.hasOwn(parent,key) && parent[key]!==null && typeof parent[key]==='object' &&
        (!edit.value || typeof edit.value!=='object' || Array.isArray(parent[key])!==Array.isArray(edit.value)))throw Error('Invalid draft field type.')
      parent[key]=edit.value
    }else{
      if(edit.path.length===1 || Array.isArray(parent))throw Error('Invalid draft deletion.')
      delete parent[key]
    }
  }
  if(Object.hasOwn(fields,'controls') && !Object.keys(fields.controls).length)delete fields.controls
  return {...base,...fields}
}

export class UnreadableDrafts extends Error {}
export class ChangedDraft extends Error {}

export type ProjectStorage=Pick<Storage,'length'|'key'|'getItem'|'setItem'|'removeItem'>
export type ProjectStorageFactory=(owner:DraftOwner,namespace:string)=>ProjectStorage

export class ProjectDraftStore{
  private key:string
  private storage:ProjectStorage
  readonly owner:DraftOwner
  private partitioned:boolean
  constructor(storage:ProjectStorage, owner:DraftOwner, partitioned=false){
    this.partitioned=partitioned
    this.storage=storage
    this.owner=owner
    if(!validOwner(owner,owner.profileId))throw Error('Draft ownership is unavailable.')
    this.key=prefix+encodeURIComponent(owner.contextId)+'/'+owner.profileId
  }
  private validRecord(r:ProjectInputRecord){
    if(!r || r.version!==1 || !validOwner(r,this.owner.profileId) || r.contextId!==this.owner.contextId ||
      !uuid.test(r.projectId) || !uuid.test(r.workspaceId) || !Number.isSafeInteger(r.revision))return false
    const label=r.recoveryLabel
    if(label!==undefined && (!label || ![label.profileName,label.projectName,label.workspaceName,label.focusName ?? '']
      .every(name=>typeof name==='string' && name.length<=1024) || typeof label.lastActivity!=='string' ||
      !Number.isFinite(Date.parse(label.lastActivity))))return false
    if(r.kind==='genesis')return !!r.input && r.input.workspaceId===r.workspaceId && typeof r.input.body==='string' &&
      Array.isArray(r.input.chart?.series) && Number.isSafeInteger(r.environmentRevision) && Number.isSafeInteger(r.workspaceRevision) &&
      (!r.command || uuid.test(r.command.requestId) && r.command.compositionRevision===r.revision)
    if(!uuid.test(r.focusId))return false
    if(r.kind==='draw-placement')return !!r.style && Array.isArray(r.style.points) && !!r.rect
    return uuid.test(r.elementId) && Object.hasOwn(workbenchNames,r.kind) && Array.isArray(r.edits)
  }
  private targetKey(record:ProjectInputRecord){
    if(!this.partitioned)return this.key
    const target=[record.generation,record.projectId,record.workspaceId,record.kind]
    if(record.kind!=='genesis')target.push(record.focusId)
    if(record.kind!=='genesis' && record.kind!=='draw-placement')target.push(record.elementId)
    return this.key+'/'+JSON.stringify(target)
  }
  private keys(){
    if(!this.partitioned)return [this.key]
    const keys:string[]=[]
    for(let i=0;i<this.storage.length;i++){
      const key=this.storage.key(i)
      if(key?.startsWith(this.key+'/'))keys.push(key)
    }
    return keys
  }
  list():ProjectInputRecord[]{return this.keys().flatMap(key=>this.read(key))}
  private read(key:string):ProjectInputRecord[]{
    const raw=this.storage.getItem(key)
    if(raw===null)return []
    if(raw.length*2>limit)throw new UnreadableDrafts('Draft storage exceeds its limit.')
    let rows:ProjectInputRecord[]
    try{rows=JSON.parse(raw)}catch{throw new UnreadableDrafts('Unreadable Project drafts.')}
    if(!Array.isArray(rows) || !rows.every(r=>this.validRecord(r) && this.targetKey(r)===key))throw new UnreadableDrafts('Unreadable Project drafts.')
    return rows
  }
  sameTarget(a:ProjectInputRecord,b:ProjectInputRecord){
    if(a.projectId!==b.projectId || a.workspaceId!==b.workspaceId || a.generation!==b.generation)return false
    if(a.kind==='genesis' || b.kind==='genesis')return a.kind===b.kind
    if(a.focusId!==b.focusId)return false
    if(a.kind==='draw-placement' || b.kind==='draw-placement')return a.kind===b.kind
    return a.elementId===b.elementId
  }
  clearUnreadable(){
    for(const key of this.keys()){
      try{this.read(key)}catch(error){
        if(!(error instanceof UnreadableDrafts))throw error
        this.storage.removeItem(key)
      }
    }
  }
  save(record:ProjectInputRecord,expected?:{known?:ProjectInputRecord}){
    if(record.generation!==this.owner.generation || !this.validRecord(record))throw Error('Draft target mismatch.')
    const key=this.targetKey(record)
    const existing=this.read(key)
    if(expected && JSON.stringify(existing.find(r=>this.sameTarget(r,record)))!==JSON.stringify(expected.known))
      throw new ChangedDraft('The retained draft changed. Reopen the editor to review it.')
    const rows=existing.filter(r=>!this.sameTarget(r,record))
    const raw=JSON.stringify([...rows,record])
    // Count namespaces without reading input owned by another profile or context.
    let otherNamespaces=0
    for(let i=0;!this.partitioned && i<this.storage.length;i++){
      const key=this.storage.key(i)
      if(key?.startsWith(prefix) && key!==this.key)otherNamespaces++
    }
    if(otherNamespaces>=16 || 2*(key.length+raw.length)>limit)throw Error('Project drafts exceed the tab storage limit.')
    this.storage.setItem(key,raw)
  }
  confirms(record:ProjectInputRecord){
    return this.read(this.targetKey(record)).some(row=>JSON.stringify(row)===JSON.stringify(record))
  }
  remove(record:ProjectInputRecord){
    const key=this.targetKey(record)
    const existing=this.read(key)
    const rows=existing.filter(r=>JSON.stringify(r)!==JSON.stringify(record))
    if(rows.length===existing.length)return false
    if(rows.length)this.storage.setItem(key,JSON.stringify(rows))
    else this.storage.removeItem(key)
    return true
  }
}
