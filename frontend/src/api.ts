import {RequestError} from './request-error.ts'
export {RequestError} from './request-error.ts'
import {isPrimary,primaryTransfer,primaryJSON,hasPrimarySession,primaryLogout,switchPrimaryProfile} from './primary-client.ts'
import type {FocusAPIv1} from './focus-contract'

export interface Profile { generation?:string; id: string; name: string; revision: number }

const key = 'portfolio.session'
async function request<T>(path: string, method: string, body?: unknown, checkSession=false): Promise<T> {
  if(isPrimary()){
    const result=await primaryJSON<T>(path,method,body)
    notifyComposition(path,method)
    return result
  }
  const launch = path === '/api/session' && method === 'POST'
  const token = launch ? null : sessionStorage.getItem(key)
  const headers = new Headers()
  if (token) headers.set('Authorization', 'Bearer ' + token)
  if (body !== undefined) headers.set('Content-Type', 'application/json')
  const res = await fetch(path, {method, headers, body: JSON.stringify(body), credentials: 'omit', redirect: 'error'})
  if (!res.ok) {
    if (res.status === 401 && token && sessionStorage.getItem(key) === token) sessionStorage.removeItem(key)
    throw new RequestError(res.status, (await res.json()).error)
  }
  const result = res.status === 204 ? undefined as T : await res.json()
  if (checkSession && sessionStorage.getItem(key)!==token) throw new RequestError(401,'session_required')
  notifyComposition(path,method)
  return result
}
function notifyComposition(path:string,method:string){
  if (method==='POST' && ['/api/v1/focus/sheet','/api/v1/focus/chart','/api/v1/focus/structured','/api/v1/focus/elements','/api/v1/focus/change'].includes(path) && typeof window!=='undefined') {
    window.dispatchEvent(new Event('portfolio-composition-committed'))
  }
}
export const hasSession = () => isPrimary()?hasPrimarySession():sessionStorage.getItem(key) !== null
export async function unlock(code: string) {
  const result = await request<{token:string}>('/api/session', 'POST', {code})
  sessionStorage.setItem(key, result.token)
}
export interface ClientContext { contextId: string; profileId: string; generation: string }
export const readClientContext = () => request<ClientContext>('/api/client-context','GET',undefined,true)
export const readProfile = () => request<Profile>('/api/profile','GET')
export const renameProfile = (name:string,revision:number) => request<Profile>('/api/profile','PATCH',{name,revision})
export async function logout() {
  if(isPrimary())return primaryLogout()
  await request<void>('/api/session','DELETE',{confirm:true})
  sessionStorage.removeItem(key)
}

export interface Preferences {notificationTime?:string;bindings: Record<string,string>; showOverlayHints: boolean; revision: number}
export interface Settings {preferences: Preferences; defaults: Record<string,string>; profiles: Profile[]; databaseBytes: number}
export const readSettings = () => request<Settings>('/api/settings','GET')
export const createProfile = (name:string) => request<Profile>('/api/profiles','POST',{name})
export const deleteProfile = (profile:Profile,confirmation:string,password?:string) => isPrimary()
  ?primaryTransfer('/api/profiles','DELETE',JSON.stringify({id:profile.id,generation:profile.generation,revision:profile.revision,confirmation,password}),'application/json',async()=>{})
  :request<void>('/api/profiles','DELETE',{id:profile.id,revision:profile.revision,confirmation})
export const savePreferences = (preferences:Preferences) => request<Preferences>('/api/preferences','PUT',preferences)
export async function switchProfile(id:string) {
  if(isPrimary()){await switchPrimaryProfile(id);return}
  const result = await request<{token:string}>('/api/profile/switch','POST',{id})
  sessionStorage.setItem(key,result.token)
}
export async function shutDown(){
  await request<void>('/api/shutdown','POST',{confirm:true})
  sessionStorage.removeItem(key)
}

export type TreeName = 'skills' | 'interests' | 'notes'
export type EntryKind = 'directory' | 'text' | 'url' | 'milestone'
export interface DirectoryEntry {id:string;parent:string;kind:EntryKind;label:string;body:string;originalTitle?:string;createdAt?:string;modifiedAt?:string}
export interface DirectoryTree {quickNoteDestination?:string;revision:number;entries:DirectoryEntry[]}
export type Trees = Record<TreeName,DirectoryTree>
export interface DirectoryChange extends Partial<DirectoryEntry> {
  action:'create'|'edit'|'move'|'delete'; before?:string;confirm?:boolean
}
export const readDirectory=(tree:TreeName)=>request<DirectoryTree>('/api/directories/'+tree,'GET')
export const writeDirectory=(tree:TreeName,revision:number,change:DirectoryChange)=>
  request<{id:string}>('/api/directories/'+tree,'POST',{...change,revision})

export const setQuickNoteDestination=(revision:number,id:string)=>
  request<{id:string}>('/api/directories/notes','POST',{action:'setQuickNoteDestination',revision,id})

export type Recurrence=''|'daily'|'weekly'|'monthly'|'yearly'
export interface Reminder {dateOnly?:string;id:string;title:string;description:string;due:number|null;recurrence:Recurrence;completed:boolean;revision:number}
export interface ReminderChange extends Partial<Omit<Reminder,'completed'>> {action:'create'|'edit'|'complete'|'reopen'|'delete';confirm?:boolean}
export const readReminders=()=>request<Reminder[]>('/api/reminders','GET')
export const writeReminder=(change:ReminderChange)=>request<null>('/api/reminders','POST',change)
export const readDueCount=()=>request<number>('/api/reminders/due','GET')

export interface Project {folderId:string;initiated?:boolean;id:string;name:string;revision:number;createdAt:string;modifiedAt:string}
export interface Environment {projectId:string;revision:number}
export interface ProjectSnapshot {folders:ProjectFolder[];activeProject?:Project;workspaces?:WorkspaceSet;projects:Project[];environment:Environment}
export const readProjects=()=>request<ProjectSnapshot>('/api/projects','GET')
export interface ProjectFolder {id:string;parentId:string;name:string;revision:number}
export interface ProjectFolderCommand {action:'create'|'rename'|'move'|'delete';id?:string;parentId?:string;name?:string;revision?:number;confirmation?:string}
export const writeProjectFolder=(command:ProjectFolderCommand)=>request<ProjectFolder>('/api/projects/folders','POST',command)
export const moveProject=(project:Project,folderId:string)=>request<Project>('/api/projects/move','POST',{id:project.id,revision:project.revision,folderId})
export const createProject=(name:string,folderId='')=>request<Project>('/api/projects','POST',folderId?{name,folderId}:{name})
export const renameProject=(project:Project,name:string)=>request<Project>('/api/projects','PATCH',{id:project.id,revision:project.revision,name})
export const deleteProject=(project:Project,confirmation:string)=>request<void>('/api/projects','DELETE',{id:project.id,revision:project.revision,confirmation})
export const launchProject=(project:Project,environment:Environment)=>request<Environment>('/api/projects/launch','POST',{
  id:project.id,revision:project.revision,environmentRevision:environment.revision
})
export const returnFromProject=(environment:Environment,discard=false,reminderId?:string)=>request<Environment>('/api/projects/return','POST',{
  id:environment.projectId,environmentRevision:environment.revision,...(discard?{discard:true}:{}),reminderId
})

export interface Workspace {id:string;name:string}
export interface Viewport {x:number;y:number;height:number;zoom:number;revision:number}
export interface WorkspaceSet {viewport:Viewport;revision:number;selected:string;entries:Workspace[]}
export type WorkspaceCommand =
  | {action:'create';name:string}
  | {action:'rename';id:string;name:string}
  | {action:'select';id:string}
  | {action:'move';id:string;step:-1|1}
  | {action:'delete';id:string;confirmation:string}
export const writeWorkspace=(environment:Environment,revision:number,command:WorkspaceCommand)=>
  request<WorkspaceSet>('/api/workspaces','POST',{...command,projectId:environment.projectId,environmentRevision:environment.revision,revision})

export const saveViewport=(environment:Environment,workspaceId:string,workspaceRevision:number,viewport:Viewport)=>
  request<Viewport>('/api/workspaces/viewport','PUT',{projectId:environment.projectId,environmentRevision:environment.revision,workspaceId,workspaceRevision,...viewport})

export type * from './focus-contract'

// Versioned native adapter. Reads also carry an authenticated environment scope.
export const focusV1: FocusAPIv1 = {
  visual: (scope,command)=>request("/api/v1/focus/visual","POST",{...scope,...command}),
  composition: scope => request('/api/v1/focus/composition', 'POST', scope),
  detail: (scope, focusId) => request('/api/v1/focus/detail', 'POST', {...scope, focusId}),
  genesis: (scope, command) => request('/api/v1/focus/create', 'POST', {...scope, ...command}),
  receipt: (scope, requestId) => request('/api/v1/focus/receipt', 'POST', {...scope, requestId}),
  change: (scope, command) => request('/api/v1/focus/change', 'POST', {...scope, ...command}),
  text: (scope, command) => request('/api/v1/focus/text', 'POST', {...scope, ...command})
}

import type {ElementCommand,FocusDetail,FocusScope,NativeSource,SourceCommand} from './focus-contract'
export const changeElements=(scope:FocusScope,command:ElementCommand)=>request<FocusDetail>('/api/v1/focus/elements','POST',{...scope,...command})
export const readSources=()=>request<NativeSource[]>('/api/sources','GET')
export const changeSource=(command:SourceCommand)=>request<NativeSource[]>('/api/sources','POST',command)

export const resolveSources=(ids:string[])=>request<import('./focus-contract').SourceResolution[]>('/api/sources/resolve','POST',{ids})
export const readManagedFile=(id:string)=>request<{data:string;name:string}>('/api/sources/file','POST',{id})

import type {WorkContent,NativeAlert,MilestoneProjection,NotificationPolicy} from './focus-contract'
export const saveWorkContent=(scope:FocusScope,focusId:string,elementId:string,contentRevision:number,work:WorkContent)=>request<FocusDetail>('/api/v1/focus/work','POST',{...scope,focusId,elementId,contentRevision,work})
export const readMilestones=()=>request<MilestoneProjection[]>('/api/milestones','GET')
export const acknowledgeAlert=(id:string,occurrence:string)=>request<void>('/api/alerts','POST',{id,occurrence})
export const readAlerts=()=>request<NativeAlert[]>('/api/alerts','GET')
export const readNotificationPolicy=(scope:FocusScope,focusId:string)=>request<NotificationPolicy>('/api/notification-policy','POST',{...scope,focusId})
export const saveNotificationPolicy=(scope:FocusScope,focusId:string,revision:number,level:'project'|'focus',enabled:boolean|null)=>request<NotificationPolicy>('/api/notification-policy','PUT',{...scope,focusId,revision,level,enabled})

export const navigateWork=(origin:Environment,workspaceRevision:number,{projectId,workspaceId,focusId,elementId,itemId}:import('./focus-contract').WorkTarget,confirmed:boolean,discard:boolean,sourceId?:string)=>
  request<Environment>('/api/work-target','POST',{
    origin,workspaceRevision,target:{projectId,workspaceId,focusId,elementId,itemId:sourceId?'':itemId},
    confirmed,discard,...(sourceId?{sourceId}:{})
  },!!sourceId)

import type {StructuredContent} from './focus-contract'
export const saveStructured=(scope:FocusScope,focusId:string,elementId:string,contentRevision:number,structured:StructuredContent,convertedColumns:string[]=[])=>request<FocusDetail>('/api/v1/focus/structured','POST',{...scope,focusId,elementId,contentRevision,structured,convertedColumns})
export const transferCard=(scope:FocusScope,focusId:string,sourceId:string,sourceRevision:number,destinationId:string,destinationRevision:number,cardId:string,index:number)=>request<FocusDetail>('/api/v1/focus/transfer','POST',{...scope,focusId,sourceId,sourceRevision,destinationId,destinationRevision,cardId,index})

async function mediaRequest<T>(path:string,read:(res:Response)=>Promise<T>,signal?:AbortSignal,file?:File){
  if(isPrimary())return primaryTransfer('/api/media/'+path,file?'POST':'GET',file,file?'application/octet-stream':undefined,read,signal)
  const token=sessionStorage.getItem(key)
  const headers=new Headers()
  if(token)headers.set('Authorization','Bearer '+token)
  if(file)headers.set('Content-Type','application/octet-stream')
  const res=await fetch('/api/media/'+path,{method:file?'POST':'GET',headers,body:file,signal,credentials:'omit',redirect:'error'})
  if(!res.ok){
    if(res.status===401 && sessionStorage.getItem(key)===token)sessionStorage.removeItem(key)
    throw new RequestError(res.status,(await res.json()).error)
  }
  if(sessionStorage.getItem(key)!==token)throw new RequestError(401,'session_required')
  const result=await read(res)
  if(signal?.aborted)throw new DOMException('Cancelled','AbortError')
  if(sessionStorage.getItem(key)!==token)throw new RequestError(401,'session_required')
  return result
}
export const mediaV1={
  importFile(file:File,parentId='',signal?:AbortSignal):Promise<NativeSource>{
    return mediaRequest('import?'+new URLSearchParams({name:file.name,parentId}),r=>r.json(),signal,file)
  },
  download:(id:string,signal?:AbortSignal)=>mediaRequest('file/'+encodeURIComponent(id),r=>r.blob(),signal),
  preview:(id:string,signal?:AbortSignal)=>mediaRequest('preview/'+encodeURIComponent(id),async r=>({
    blob:await r.blob(),width:Number(r.headers.get('X-Image-Width')),height:Number(r.headers.get('X-Image-Height'))
  }),signal),
  capacity:():Promise<{used:number;limit:number}>=>mediaRequest('capacity',r=>r.json())
}

import type {DrawContent, LogicalRect} from './focus-contract'
export interface WorkspaceAnnotation { id:string; rect:LogicalRect; draw:DrawContent }
export interface WorkspaceInk { workspaceId:string; revision:number; entries:WorkspaceAnnotation[]; canUndo:boolean; canRedo:boolean }
export type InkAction = {action:'draw';rect:LogicalRect;draw:DrawContent} | {action:'erase';ids:string[]} | {action:'undo'|'redo'}
export const workspaceInk = {
  read:(scope:FocusScope)=>request<WorkspaceInk>('/api/workspaces/ink','POST',scope),
  change:(scope:FocusScope,revision:number,action:InkAction)=>request<WorkspaceInk>('/api/workspaces/ink','PUT',{...scope,revision,...action})
}

import type {ChartContent, ChartProjection, SheetPage, SheetPatch} from './calculation-contract'
export const sheetPage=(scope:FocusScope,focusId:string,elementId:string,row:number,column:number,rows:number,columns:number)=>request<SheetPage>('/api/v1/focus/sheet-page','POST',{...scope,focusId,elementId,row,column,rows,columns})
export const patchSheet=(scope:FocusScope,focusId:string,elementId:string,contentRevision:number,patch:SheetPatch)=>request<FocusDetail>('/api/v1/focus/sheet','POST',{...scope,focusId,elementId,contentRevision,patch})
export const chartProjection=(scope:FocusScope,focusId:string,elementId:string)=>request<ChartProjection>('/api/v1/focus/chart-projection','POST',{...scope,focusId,elementId})
export const saveChart=(scope:FocusScope,focusId:string,elementId:string,contentRevision:number,chart:ChartContent)=>request<FocusDetail>('/api/v1/focus/chart','POST',{...scope,focusId,elementId,contentRevision,chart})

import type {QualifiedSource, QualifiedSourceQuery, QualifiedSourceResults} from './qualified-source-contract'
import type {EntityRelationship, ManagedSourceQuery, RelationshipChange} from './slice-h-types'

function profileRequest<T>(path: string, body?: unknown): Promise<T> {
  return request<T>(path, body === undefined ? 'GET' : 'POST', body, true)
}

export const searchSources = (query: QualifiedSourceQuery | ManagedSourceQuery) =>
  profileRequest<QualifiedSourceResults>('/api/sources/search', query)
export const listSourceRelationships = (entityId: string, offset: number, limit: number) =>
  profileRequest<{items: EntityRelationship[]; more: boolean}>('/api/sources/relationships', {action: 'list', entityId, offset, limit})
export const changeSourceRelationship = (change: RelationshipChange) =>
  profileRequest<{items: EntityRelationship[]}>('/api/sources/relationships', change)
export const copyManagedFile = (id: string, revision: number, parentId: string, name: string) =>
  profileRequest<QualifiedSource>('/api/sources/copy', {id, revision, parentId, name})

export type LinkContext = 'skills' | 'interests' | 'notes' | 'reminders' | 'overlay'
export interface SourceLink {
  id: string
  revision: number
  context: LinkContext | 'project'
  ownerId: string
  targetId: string
  label: string
  targetKind: 'entity' | 'file' | 'folder'
  missing: boolean
  projectId?: string
  workspaceId?: string
  focusId?: string
}
export type LinkChange =
  | {action: 'create'; context: LinkContext; ownerId: string; targetId: string; label?: string}
  | {action: 'update'; id: string; revision: number; targetId: string; label?: string}
  | {action: 'delete'; id: string; revision: number}
export const listLinks = (context: LinkContext, ownerId: string, offset: number, limit: number) =>
  profileRequest<{items: SourceLink[]; more?: boolean}>('/api/sources/links', {action: 'list', context, ownerId, offset, limit})
export const inspectLinks = (targetId: string, offset: number, limit: number) =>
  profileRequest<{items: SourceLink[]; more?: boolean}>('/api/sources/links', {action: 'inspect', targetId, offset, limit})
export const changeLink = (change: LinkChange) =>
  profileRequest<{items: SourceLink[]}>('/api/sources/links', change)

export interface TimerSnapshot {
  state: 'idle' | 'running' | 'paused' | 'completed'
  revision: number
  remainingSeconds: number
  deadline: number
}
type TimerChange = {action: 'start'; revision: number; seconds: number} |
  {action: 'pause' | 'resume' | 'reset'; revision: number}
export const readTimer = () => profileRequest<TimerSnapshot>('/api/timer')
export const changeTimer = (change: TimerChange) => profileRequest<TimerSnapshot>('/api/timer', change)
