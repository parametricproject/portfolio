import {boundKey,keyAction} from './navigation.ts'
import type {DirectoryTree,Environment,Settings} from './api'
import type {WorkTarget} from './focus-contract'

/** Sol supplies one Overlay component to the application bootstrap. */
export interface ShellOverlayProps {
  canRestore?:()=>boolean
  onWorkTarget?:(target:WorkTarget)=>Promise<boolean>
  onManagedLocation?:(sourceId:string,target:WorkTarget)=>Promise<boolean>
  onProfileReminder?:(id:string)=>Promise<boolean>
  notes:DirectoryTree
  refreshNotes:()=>Promise<void>
  environment:Environment
  settings:Settings
  busy:boolean
  expired:()=>void
  onEnterOverlay?:()=>void // supplied by App at integration, synchronous and idempotent
  onResumeEnvironment:()=>void
  unfinishedProject?:boolean
  onMenu:(discardConfirmed?:boolean)=>Promise<void>
  onSettings:()=>Promise<void>
}
export interface MenuRequest {
  folderId?: string
  entryId?:string
  target:'restore'|'projects'|'settings'|'skills'|'reminders'
}

export function handleProjectReturnKey(event:KeyboardEvent, bindings:Record<string,string>, activate:()=>void) {
  const key=boundKey(event.key,bindings)
  if (event.key!=='Enter' && key!=='Enter') return
  const action=keyAction(event,false,false,false,key)
  if (action==='consume' || action==='control') event.preventDefault()
  if (action==='control') activate()
}

// ProjectEnvironment exposes these operations to the application shell.
export type ProjectDeparture = 'menu' | 'settings' | 'workspace' | 'close-editor' | 'park'
export interface ProjectInteractionsV1 {
  enterOverlay(): void
  focusEnvironment(): void
  prepareDeparture(target: ProjectDeparture): Promise<boolean>
  flushViewport(): Promise<void>
}

// Prompts precede shell busy state so their Save/Create actions remain usable.
export class ProjectDepartureGate {
  pending = false
  async run(prepare:()=>Promise<boolean>, stillCurrent:()=>boolean, proceed:()=>Promise<void>) {
    if(this.pending)return
    this.pending=true
    try{
      if(await prepare() && stillCurrent())await proceed()
    }finally{
      this.pending=false
    }
  }
}
