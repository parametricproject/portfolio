import {render} from 'svelte/server'
export {ProjectMode} from '../src/project-mode.svelte'
import ProjectEnvironment from '../src/ProjectEnvironment.svelte'
const project={id:'sample',name:'<Plan>',createdAt:'2026-12-05T12:00:00Z',modifiedAt:'2026-12-05T12:00:00Z',revision:3}
const idle=async()=>{}
export const environment=(zoom=1,initiated=false)=>render(ProjectEnvironment,{props:{
  project:{...project,initiated},environment:{projectId:project.id,revision:1},expired:()=>{},workspaces:{viewport:{x:0,y:0,height:540,zoom,revision:1},entries:[{id:'a',name:'Workspace 1'}],selected:'a',revision:1},update:async()=>true,reload:async()=>true,bindings:{Enter:'Enter'},profile:{id:'p',name:'Owner',revision:1},busy:false,message:''
}}).body
import TableSizePicker from '../src/TableSizePicker.svelte'
export const tableSize=(rowCount=2,columnCount=2)=>render(TableSizePicker,{props:{rowCount,columnCount,choose:()=>{}}}).body
import FocusGenesis from '../src/FocusGenesis.svelte'
export const genesisForm=(body:string,prompt:boolean,initialType:import('../src/focus-contract').NativeKind|'empty'='wb08.text')=>render(FocusGenesis,{props:{
  body,initialType,rowCount:2,columnCount:2,prompt,busy:false,saving:false,frozen:false,detached:false,notice:'',
  canCreate:true,submit:idle,keepEditing:idle,discard:idle,closeDraft:idle
}}).body

import WorkspaceFocus from '../src/WorkspaceFocus.svelte'
import {sourceContext,type ProjectSources} from '../src/project-sources.svelte'
import TextTools from '../src/TextTools.svelte'
export const referencePicker=(catalog:ProjectSources)=>render(TextTools,{
  context:new Map([[sourceContext,catalog]]),props:{disabled:false,format:()=>{},insert:()=>{}}
}).body
export {SourceCatalog} from '../src/project-sources.svelte'
import type {NativeSource,SourceResolution,FocusDetail} from '../src/focus-contract'
const sources=(found:SourceResolution[])=>new Map([[sourceContext,{option:(s:NativeSource)=>s.name,all:()=>found.flatMap(r=>r.source ? [r.source] : []),choices:()=>found.flatMap(r=>r.source ? [r.source] : []),resolved:()=>found,observe:()=>{}}]])
export const card=(detail:FocusDetail,authoring=true,found:SourceResolution[]=[],left=10)=>render(WorkspaceFocus,{context:sources(found),props:{
  authoring,detail,rect:detail.focus.rect,left,scale:1,selected:true,locked:false,choose:idle,expand:idle,openActions:idle,begin:idle
}}).body

import FocusPlacement from '../src/FocusPlacement.svelte'
export const placement=()=>render(FocusPlacement,{props:{left:12,top:15,scale:1,side:'right',create:idle}})

import FocusEditor from '../src/FocusEditor.svelte'
import type {FocusScope} from '../src/focus-contract'
export const editor=(detail:FocusDetail,scope:FocusScope,fromExpanded=false,found:SourceResolution[]=[],initialElementId='',initialItemId='',recovery?:import('../src/project-draft-session.svelte').ProjectDraftSession)=>render(FocusEditor,{context:sources(found),props:{
  recovery,initial:detail,detail,scope,fromExpanded,initialElementId,initialItemId,bindings:{},overlay:false,busy:false,publish:()=>{},reload:async()=>true,expired:()=>{},close:()=>{}
}}).body

import ExpandedFocus from '../src/ExpandedFocus.svelte'
export {ExpandedSession} from '../src/expanded-session.svelte'
export {RequestError as ExpandedReadError,focusV1 as expandedAdapter} from '../src/api'
export const expanded=(detail:FocusDetail,status:'ready'|'unavailable'='ready',covered=false,found:SourceResolution[]=[],selectedElementId=detail.elements[0]?.id,selectedItemId='')=>render(ExpandedFocus,{context:sources(found),props:{
  detail,status,covered,selectedElementId,selectedItemId,bindings:{},overlay:false,busy:false,edit:()=>{},collapse:()=>{},retry:()=>{}
}}).body

import WorkspaceInkTools from '../src/WorkspaceInkTools.svelte'
import WorkspaceInkLayer from '../src/WorkspaceInkLayer.svelte'
import {InkSession} from '../src/workspace-ink-session.svelte'
import {newDraw} from '../src/visual-geometry'
import type {InkTool,InkProjection} from '../src/workspace-ink'
export {InkSession}
export const whiteboardTools=(session:InkSession)=>render(WorkspaceInkTools,{props:{session,tool:'freehand',disabled:false,radius:12,
  brushes:{freehand:newDraw('freehand'),line:newDraw('line'),arrow:newDraw('arrow'),rectangle:newDraw('rectangle'),ellipse:newDraw('ellipse')}
}}).body
export const inkLayer=(session:InkSession,tool:InkTool,enabled:boolean,projection:InkProjection)=>render(WorkspaceInkLayer,{
  props:{session,tool,enabled,projection,brush:newDraw('freehand'),radius:10,begin:()=>true}
}).body
import ChartPlot from '../src/ChartPlot.svelte'
import type {ChartContent,ChartProjection} from '../src/calculation-contract'
export const chartPlot=(chart:ChartContent,projection:ChartProjection)=>render(ChartPlot,{props:{chart,projection,summary:true}}).body

export {readFocusSnapshot} from '../src/ProjectFocuses.svelte'

import SpreadsheetGrid from '../src/SpreadsheetGrid.svelte'
import CalculationChart from '../src/CalculationChart.svelte'
import type {ComputationalElement} from '../src/focus-contract'
import type {SpreadsheetDraft} from '../src/calculation-draft'

export const sheetBindings = (element: Extract<ComputationalElement, {type:'wb05.spreadsheet'}>, draft: SpreadsheetDraft, catalog: ProjectSources) =>
  render(SpreadsheetGrid, {context: new Map([[sourceContext, catalog]]), props: {element, draft}}).body
export const chartBindings = (chart: ChartContent, catalog: ProjectSources) =>
  render(CalculationChart, {context: new Map([[sourceContext, catalog]]), props: {chart, editable: true}}).body

import TableEditor from '../src/TableEditor.svelte'
import type {StructuredDraft} from '../src/work-draft'
export const tableCell = (draft:StructuredDraft, rowId:string, colId:string, found:SourceResolution[]) =>
  render(TableEditor, {context:sources(found), props:{draft, rowId, colId, open:false, disabled:false,
    activateOptions:()=>{}, cancelReview:()=>{}}}).body

import CalculationSource from '../src/CalculationSource.svelte'
import KanbanEditor from '../src/KanbanEditor.svelte'
import type {SourceChoice} from '../src/calculation-draft'
import type {StructuredDraft} from '../src/work-draft'
export const sourceChoice=(elements:FocusDetail['elements'],selection:SourceChoice)=>render(CalculationSource,{
  context:sources([]),props:{elements,selection,choose:()=>{}}
}).body
export const stagedTransfer=(draft:StructuredDraft,rows:FocusDetail['elements'])=>render(KanbanEditor,{
  context:sources([]),props:{draft,rows,dirty:false,disabled:false,transfer:()=>{}}
}).body

export {ProjectDraftSession} from '../src/project-draft-session.svelte'
