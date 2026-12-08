import type {FocusDetail,ListItem,NativeElement,NativeKind,WorkContent,WorkElement,StructuredContent} from './focus-contract'
import {reconcileText,reviewText,textDirty,textDraft,type TextDraft} from './focus-text.ts'

import {copyStructured,rebaseFields,titleIssue,type StructuredKind} from './structured-content.ts'

import {copyVisual,visualDraft,type VisualDraft} from './visual-draft.ts'

import {calculationDraft,copyChart,type ChartDraft,type SpreadsheetDraft} from './calculation-draft.ts'

export const workbenchNames:Record<NativeKind,string>={
  'wb01.kanban':'Kanban','wb02.chart':'Chart','wb03.table':'Table',
  'wb04.draw':'Draw','wb05.spreadsheet':'Spreadsheet','wb06.image':'Image',
  'wb07.milestone':'Milestone','wb08.text':'Text','wb09.list':'Reminder/List'
}
export const placementSize:Record<NativeKind,{width:number;height:number}>={
  'wb05.spreadsheet':{width:480,height:320},
  'wb02.chart':{width:400,height:300},
  'wb04.draw':{width:160,height:96},
  'wb06.image':{width:480,height:320},
  'wb01.kanban':{width:300,height:360},
  'wb03.table':{width:480,height:320},
  'wb08.text':{width:480,height:320},
  'wb07.milestone':{width:320,height:160},
  'wb09.list':{width:400,height:320}
}
export function elementCaption(row:NativeElement,index:number){
  const name=workbenchNames[row.type]
  if('draw' in row)return name+' · '+row.draw.kind+' '+(index+1)
  if('chart' in row && row.chart.title)return name+' · '+row.chart.title
  if('sheet' in row || 'chart' in row)return name+' '+(index+1)
  if('image' in row)return name+' '+(index+1)
  return row.type==='wb08.text' ? name+' '+(index+1) : name+' · '+('structured' in row?row.structured.title:row.work.title)
}

export function copyWork(work:WorkContent):WorkContent{
  return {title:work.title,completed:work.completed ?? false,date:work.date ?? '',notify:work.notify ?? false,references:[...(work.references ?? [])],
    items:(work.items ?? []).map(item=>({id:item.id,title:item.title,completed:item.completed ?? false,date:item.date ?? '',time:item.time ?? '',
      recurrence:item.recurrence ?? '',references:[...(item.references ?? [])]}))}
}
export function newItem():ListItem{
  return {id:'',title:'',completed:false,date:'',time:'',recurrence:'',references:[]}
}

export interface WorkDraft{
  type:WorkElement['type'];focusId:string;elementId:string;revision:number;missing:boolean
  work:WorkContent;savedWork:WorkContent;conflict?:{work:WorkContent;revision:number}
}
export interface StructuredDraft {
  type:StructuredKind;focusId:string;elementId:string;revision:number;missing:boolean
  controls?:{cardId:string;destination:string;destinationRevision:number;position:string}
  structured:StructuredContent;saved:StructuredContent;convertedColumns:string[];conflict?:{structured:StructuredContent;revision:number}
}
export type EditorDraft=TextDraft|WorkDraft|StructuredDraft|VisualDraft|SpreadsheetDraft|ChartDraft
export function editorDraft(focusId:string,row:NativeElement):EditorDraft{
  if('sheet' in row || 'chart' in row)return calculationDraft(focusId,row)
  if(row.type==='wb04.draw'||row.type==='wb06.image')return visualDraft(focusId,row)
  if(row.type==='wb08.text')return textDraft(focusId,row)
  if('structured' in row)return {focusId,elementId:row.id,type:row.type,revision:row.contentRevision,missing:false,
    structured:copyStructured(row.structured,row.type),saved:copyStructured(row.structured,row.type),convertedColumns:[]}
  return {focusId,elementId:row.id,type:row.type,revision:row.contentRevision,missing:false,
    work:copyWork(row.work),savedWork:copyWork(row.work)}
}
export function editorDirty(d:EditorDraft){
  if('patch' in d)return !!(d.patch.cells.length || d.patch.axes.length || d.patch.copies?.length)
  if('chart' in d)return JSON.stringify(d.chart)!==JSON.stringify(d.saved)
  if('visual' in d)return JSON.stringify(copyVisual(d.visual))!==JSON.stringify(d.saved)
  if('structured' in d)return JSON.stringify(d.structured)!==JSON.stringify(d.saved)
  return d.type==='wb08.text' ? textDirty(d) : JSON.stringify(submittedWork(d.work))!==JSON.stringify(d.savedWork)
}
export function blankNewItem(item:ListItem){
  return item.id==='' && item.title==='' && !item.completed && !item.date && !item.time && !item.recurrence && !item.references.length
}

export function submittedWork(work:WorkContent){
  const copy=copyWork(work)
  copy.items=copy.items.filter(item=>!blankNewItem(item))
  return copy
}

function validDate(value:string){
  if(!/^\d{4}-\d{2}-\d{2}$/.test(value) || value.startsWith('0000'))return false
  const date=new Date(value+'T00:00:00Z')
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0,10)===value
}

export function workIssue(d:WorkDraft){
  const title=titleIssue(d.work.title,workbenchNames[d.type])
  if(title)return title
  if(d.type==='wb07.milestone'){
    if(d.work.date && !validDate(d.work.date))return 'Choose a valid Milestone target date.'
    return d.work.notify && !d.work.date ? 'Choose a Milestone target date to enable its notification.' : ''
  }
  const existing=new Set(d.savedWork.items.map(i=>i.id))
  for(const [index,item] of d.work.items.entries()){
    if(blankNewItem(item))continue
    const label='Item '+(index+1)
    if(item.id && !existing.has(item.id))return label+' was removed. Remove it from the draft or keep it as a new item.'
    const problem=titleIssue(item.title,label)
    if(problem)return problem
    if(item.date && !validDate(item.date))return label+' needs a valid reminder date.'
    if(item.time && !/^([01]\d|2[0-3]):[0-5]\d$/.test(item.time))return label+' needs a valid local time.'
    if(!item.date && (item.time || item.recurrence))return label+' needs a date for its time or repeat interval.'
  }
  return ''
}

export function validWork(d:WorkDraft){return !workIssue(d)}

// A lost response can contain assigned item IDs and Core-generated successors.
// Only recognize the submitted content at the immediately following revision.
export function confirmedWork(d:WorkDraft,row:WorkElement){
  if(row.id!==d.elementId || row.focusId!==d.focusId || row.type!==d.type || row.contentRevision!==d.revision+1)return false
  const remote=copyWork(row.work),sent=submittedWork(d.work)
  if(remote.items.length<sent.items.length)return false
  const previous=new Map(d.savedWork.items.map(item=>[item.id,item]))
  const assigned=new Set<string>()
  const eligible:ListItem[]=[]
  for(const [i,item] of sent.items.entries()){
    const received=remote.items[i],prior=previous.get(item.id)
    if(!received.id || assigned.has(received.id))return false
    if(!item.id){
      if(previous.has(received.id))return false
      item.id=received.id
    }
    assigned.add(received.id)
    if(item.completed && !prior?.completed && item.date && item.recurrence)eligible.push(item)
  }
  // Core alone decides which recurring completions advance. An unrelated
  // append or a retained item that the consumer removed is not a receipt.
  for(const successor of remote.items.splice(sent.items.length)){
    if(!successor.id || assigned.has(successor.id) || previous.has(successor.id) || successor.completed)return false
    const index=eligible.findIndex(item=>item.title===successor.title && item.recurrence===successor.recurrence &&
      item.time===successor.time && successor.date>item.date && JSON.stringify(item.references)===JSON.stringify(successor.references))
    if(index<0)return false
    eligible.splice(index,1)
    assigned.add(successor.id)
  }
  return JSON.stringify(remote)===JSON.stringify(sent)
}

export function reconcileEditor(d:EditorDraft,detail:FocusDetail|undefined):EditorDraft{
  if(d.type==='wb08.text')return reconcileText(d,detail)
  const row=detail?.focus.id===d.focusId && detail.elements.find(e=>e.focusId===d.focusId && e.id===d.elementId)
  if(!row || row.type!==d.type)return {...d,missing:true}
  if(row.contentRevision<=(d.conflict?.revision ?? d.revision))return d.missing ? {...d,missing:false} : d
  if(('chart' in d || 'patch' in d) && ('chart' in row || 'sheet' in row)){
    if(!editorDirty(d) || 'chart' in row && 'chart' in d && JSON.stringify(d.chart)===JSON.stringify(copyChart(row.chart)))return calculationDraft(d.focusId,row)
    return {...d,missing:false,conflict:{row,revision:row.contentRevision}}
  }
  if('visual' in d && ('draw' in row || 'image' in row)){
    const latest=copyVisual(row)
    if(!editorDirty(d) || JSON.stringify(copyVisual(d.visual))===JSON.stringify(latest))return visualDraft(d.focusId,row)
    return {...d,missing:false,conflict:{visual:latest,revision:row.contentRevision}}
  }
  if('structured' in d && 'structured' in row){
    const latest=copyStructured(row.structured,row.type)
    if(!editorDirty(d) || JSON.stringify(copyStructured(d.structured,d.type))===JSON.stringify(latest))return editorDraft(d.focusId,row)
    return {...d,missing:false,conflict:{structured:latest,revision:row.contentRevision}}
  }
  if(!('work' in row) || !('work' in d))return {...d,missing:true}
  const saved=copyWork(row.work)
  if(!editorDirty(d) || JSON.stringify(submittedWork(d.work))===JSON.stringify(saved))return editorDraft(d.focusId,row)
  return {...d,missing:false,conflict:{revision:row.contentRevision,work:saved}}
}
export function reviewEditor(d:EditorDraft,retain:boolean):EditorDraft{
  if(d.type==='wb08.text'){
    const next=reviewText(d,retain)
    return retain ? next : {...next,body:next.saved,spans:next.savedSpans}
  }
  if('patch' in d || 'chart' in d){
    const latest=d.conflict && calculationDraft(d.focusId,d.conflict.row)
    if(!latest)return retain?d:'patch' in d?{...d,controls:undefined,patch:{cells:[],axes:[]}}:{...d,controls:undefined,chart:JSON.parse(JSON.stringify(d.saved))}
    if(!retain)return latest
    if('chart' in d && 'chart' in latest)return {...latest,chart:d.chart}
    // Structural edits and relative copy depend on the exact reviewed ordering.
    if('patch' in d && 'patch' in latest && !d.patch.axes.length && !d.patch.copies?.length &&
      d.patch.cells.every(c=>latest.sheet.rows.some(r=>r.id===c.rowId) && latest.sheet.columns.some(k=>k.id===c.columnId)))return {...latest,patch:d.patch}
    return d
  }
  if('visual' in d){
    const latest=d.conflict?.visual ?? d.saved
    return {...d,revision:d.conflict?.revision ?? d.revision,conflict:undefined,saved:copyVisual(latest),visual:copyVisual(retain?d.visual:latest)}
  }
  if('structured' in d){
    const latest=d.conflict?.structured ?? d.saved
    const structured=retain?rebaseFields(d.saved,d.structured,latest,d.type):copyStructured(latest,d.type)
    if(!structured)return d
    return {...d,controls:undefined,saved:copyStructured(latest,d.type),structured,
      convertedColumns:[],revision:d.conflict?.revision ?? d.revision,conflict:undefined}
  }
  const latest=d.conflict?.work ?? d.savedWork
  const work=copyWork(retain ? d.work : latest)
  if(retain && d.conflict && d.type==='wb09.list'){
    // A new revision invalidates previous deletion reviews. Keep all live
    // items until the consumer reviews any removal against that revision.
    const retained=new Set(work.items.map(i=>i.id))
    for(const item of copyWork(latest).items)if(!retained.has(item.id))work.items.push(item)
  }
  return {...d,revision:d.conflict?.revision ?? d.revision,savedWork:copyWork(latest),work,conflict:undefined}
}
