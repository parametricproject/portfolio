import {render} from 'svelte/server'
import WorkAlerts from '../src/WorkAlerts.svelte'
import {withMilestoneLabels} from '../src/skill-milestones'
import App from '../src/App.svelte'
import type {Entry} from '../src/navigation'
import MenuRail from '../src/MenuRail.svelte'
import SystemMenu from '../src/SystemMenu.svelte'
import PersistentOverlay from '../src/PersistentOverlay.svelte'
import RecoveryPanel from '../src/RecoveryPanel.svelte'
import QuickNote from '../src/QuickNote.svelte'
import type {MenuRequest} from '../src/shell'
import ReminderPanel from '../src/ReminderPanel.svelte'
import CreationControl from '../src/CreationControl.svelte'
import LegacyNotesMigration from '../src/LegacyNotesMigration.svelte'
import NotesContent from '../src/NotesContent.svelte'
import DirectoryPanel from '../src/DirectoryPanel.svelte'
import {directoryIndex,experienceIndex} from '../src/directories'
import ProfileManager from '../src/ProfileManager.svelte'
import PreferencesPanel from '../src/PreferencesPanel.svelte'
import QualifiedSourcePicker from '../src/QualifiedSourcePicker.svelte'
import {NativeDraftEditor} from '../src/native-draft-editor.svelte'
import PrimaryAccess from '../src/PrimaryAccess.svelte'
import PrimarySessions from '../src/PrimarySessions.svelte'

const bindings=Object.fromEntries(['ArrowLeft','ArrowRight','ArrowUp','ArrowDown','Enter','Escape','/'].map(key=>[key,key]))
const settings={preferences:{bindings,showOverlayHints:true,revision:0},defaults:bindings,profiles:[],databaseBytes:4096}
const idle=async()=>{}

export function initial() {return render(App).body}
export function nativeDraftEditor(){return new NativeDraftEditor()}
export function primaryAccess(ready:boolean|'empty'=false,protectedTransport=true,busy=false){
  return render(PrimaryAccess,{props:{
    profiles:ready==='empty'?[]:ready?[{id:'profile',name:'<Profile>',revision:1}]:null,
    protectedTransport,busy,message:'',signIn:idle,select:idle,signOut:idle,refreshProfiles:idle,claim:idle,sessionRequired:()=>{},
  }}).body
}
export function primarySessions(){
  return render(PrimarySessions,{props:{busy:false,expired:()=>{},sessionEnded:idle}}).body
}
export function sourcePicker(managed=false){
  const search=async()=>({items:[],more:false,ambiguous:false})
  return render(QualifiedSourcePicker,{props:{
    profileId:'fixture',search,managedSearch:managed?search:undefined,expired:()=>{},onSelect:()=>{},
    domains:[{id:'domain',kind:'domain',name:'<Measurements>',key:'measurements',revision:1}],
  }}).body
}
export function menu(name: string, request?:MenuRequest['target'], selectedProject='', folderId='', entryId='') {
  const projectCatalog={environment:{projectId:'',revision:1},folders:[
    {id:'outer',name:'Outer',parentId:'',revision:1},
    {id:'inner',name:'Inner',parentId:'outer',revision:1}
  ],projects:[{id:'listed',name:'Existing Project',folderId:'inner',revision:2,createdAt:'',modifiedAt:''}]}
  return render(SystemMenu, {props: {
    menuRequest:request ? {target:request,folderId,entryId} : null,projectCatalog,selectedProject,launchProject:idle,
    profile:{id:'fixture',name,revision:1},reminders:[
      {id:'due-fixture',title:'Profile reminder target',completed:false,due:100,revision:1,recurrence:''}
    ],expired:()=>{},trees:{notes:{entries:[],revision:0},skills:{entries:[],revision:0},interests:{entries:[],revision:0}},settings,change:idle,switchTo:idle,
    stop:idle,busy:false,message:'',save:idle,signOut:idle
  }}).body
}
export function overlay(showOverlayHints=true,projectId='') {
  return render(PersistentOverlay,{props:{
    notes:{revision:0,entries:[]},refreshNotes:idle,environment:{projectId,revision:0},settings:{...settings,preferences:{...settings.preferences,showOverlayHints}},
    expired:()=>{},busy:false,onResumeEnvironment:()=>{},onMenu:idle,onSettings:idle
  }}).body
}
export function profiles(name:string) {
  return render(ProfileManager,{props:{
    profiles:[{id:'fixture',name,revision:1}],active:'fixture',busy:false,change:idle,switchTo:idle
  }}).body
}
export function recovery(canRestore:boolean){
  return render(RecoveryPanel,{props:{canRestore,busy:false,expired:()=>{},prepareRecovery:()=>true,onSessionEnding:()=>{}}}).body
}
export function preferences(option:string) {
  return render(PreferencesPanel,{props:{settings,option,busy:false,change:idle}}).body
}

export function rail(axis: 'categories' | 'options', index: number, idle=false, typed=false, labels=['A','B','C']) {
  const kinds=['directory','text','url'] as const
  const items:Entry[] = labels.map((label,i) => typed ? {label,id:label,icon:kinds[i]} : {label})
  return render(MenuRail, {props: {axis, index, idle, items, label:'Sample', pick:()=>{}}}).body
}

export function reminder(completed:boolean) {
  return render(ReminderPanel,{props:{record:{id:'r',title:'Example',description:'<private>',completed,due:null,revision:1,recurrence:''},group:'Unscheduled',busy:false,change:idle,leave:()=>{},expired:()=>{},backBinding:'Escape'}}).body
}
export function note(migration=false, resolved=false) {
  const index=directoryIndex({revision:1,entries:[
    {id:'d',label:'Folder',body:'',kind:'directory',parent:''},
    {id:'n',label:'First.',body:'First. <literal>',kind:'text',parent:'d',modifiedAt:'2026-12-02T12:00:00Z'},
    {id:'loose',label:'Awaiting filing.',originalTitle:'Consumer title',body:'Awaiting filing.',kind:'text',parent:resolved?'d':''}
  ]})
  if(migration)return render(LegacyNotesMigration,{props:{index,busy:false,apply:idle}}).body
  return render(NotesContent,{props:{index,folder:'d',busy:false,apply:async()=>true,leave:()=>{},expired:()=>{},backBinding:'Escape'}}).body
}

export function creationControl(tree:'skills'|'interests'|'notes') {
  return render(CreationControl,{props:{tree,parent:'',busy:false,apply:async()=>true}}).body
}

export function skill(selected:string,parent='') {
  const index=experienceIndex({revision:1,entries:[
    {id:'folder',parent:'',kind:'directory',label:'Practice',body:''},
    {id:'loose',parent:'',kind:'text',label:'Loose',body:'Loose body'},
    {id:'link',parent:'folder',kind:'url',label:'Guide',body:'https://example.org/guide'},
    {id:'nested',parent:'folder',kind:'directory',label:'Resources',body:''},
    {id:'text',parent:'folder',kind:'text',label:'Observations',body:'<literal>'},
    {id:'unsafe',parent:'',kind:'url',label:'Invalid',body:'javascript:alert(1)'}
  ]},'skills')
  return render(DirectoryPanel,{props:{
    index,selected,parent,treeLabel:'Skills',busy:false,apply:async()=>true,enter:idle,inspect:idle,leave:idle
  }}).body
}

export function quickNote(defaultDestination:string, populated=true) {
  const notes={revision:1,entries:populated ? [
    {id:'home',parent:'',kind:'directory' as const,label:'Home',body:''},
    {id:'nested',parent:'home',kind:'directory' as const,label:'<Travel>',body:''},
    {id:'note',parent:'home',kind:'text' as const,label:'Existing note',body:'Existing note'}
  ] : []}
  return render(QuickNote,{props:{
    notes,defaultDestination,busy:false,saveNote:idle,saveDefault:idle,refreshNotes:idle,expired:()=>{},finish:()=>{}
  }}).body
}

const target={projectId:'p',workspaceId:'w',focusId:'f',elementId:'m'}
const checkpoint={...target,title:'First checkpoint',projectName:'Repair Project',date:'2026-12-20',completed:true}
export function milestoneReference(status:'ready'|'unavailable',missing=false){
  const projections=status==='unavailable'?null:missing?[]:[checkpoint]
  const index=experienceIndex(withMilestoneLabels({revision:1,entries:[
    {id:'r',parent:'',kind:'milestone',label:'',body:target.elementId}
  ]},projections),'skills')
  return render(DirectoryPanel,{props:{
    index,treeLabel:'Skills',selected:'r',parent:'',busy:false,apply:async()=>true,
    enter:()=>{},leave:()=>{},openMilestone:()=>{},milestone:projections?.[0],milestoneStatus:status
  }}).body
}
export function alerts(withDevicePreferences=false){
  return render(WorkAlerts,{props:{
    alerts:[
      {id:'a',source:'profile',title:'Call'},
      {id:'b',source:'milestone',title:'First checkpoint',projectName:'Repair Project',target},
      {id:'c',source:'list',title:'List item',projectName:'Repair Project',target:{...target,itemId:'i'}}
    ],unavailable:false,busy:false,backBinding:'Escape',canOpen:()=>true,open:()=>{},close:()=>{},
    preferences:withDevicePreferences?{reminders:true,projects:false,countdown:true,sound:false}:undefined
  }}).body
}

export function sharedAlerts(sound=false){
  return render(WorkAlerts,{props:{
    alerts:[
      {id:'reminder',source:'profile',title:'Call',occurrence:'2026-12-06'},
      {id:'timer',source:'timer',title:'Timer completed',occurrence:'run',acknowledged:true},
      {id:'older',source:'profile',title:'Older alert'}
    ],unavailable:false,busy:false,backBinding:'Escape',canOpen:()=>true,open:()=>{},close:()=>{},
    preferences:{reminders:true,projects:false,countdown:true,sound},unacknowledged:3,acknowledge:async()=>{},
    changeSound:()=>{},enableSound:()=>{}
  }}).body
}
