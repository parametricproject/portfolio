<script lang="ts">
  import {onDestroy,onMount,tick,untrack} from 'svelte'
  import {changeElements,focusV1,readProjects,saveWorkContent,saveStructured,transferCard,RequestError} from './api'
  import type {ElementOperation,FocusDetail,FocusScope,NativeElement,NativeKind,LogicalRect} from './focus-contract'
  import {editorBounds,textCommand,finishEditorSave} from './focus-text'
  import EditorActions from './EditorActions.svelte'
  import ElementTasks from './ElementTasks.svelte'
  import TextTools from './TextTools.svelte'
  import ElementText from './ElementText.svelte'
  import {editRange,formatRange,paragraphRange,replaceSpans,type Marks,type TextRange} from './text-format'
  import {tableInsertion,drawnTextRectangle,legalTextRectangle,gestureOperation,placementAction,previewElement,selectedElements,taskAllowed,type Grip,type Point} from './element-geometry'
  import {makeMark,newDraw,newImage,placementDimensions,visualBounds,type VisualPlacement} from './visual-geometry'
  import {visualIssue,visualChange} from './visual-draft'
  import MarkSurface from './MarkSurface.svelte'
  import DrawMark from './DrawMark.svelte'
  import DrawStyle from './DrawStyle.svelte'
  import ImagePicker from './ImagePicker.svelte'
  import ImageCanvas from './ImageCanvas.svelte'
  import VisualOptions from './VisualOptions.svelte'
  import VisualOnPlane from './VisualOnPlane.svelte'
  import SpreadsheetGrid from './SpreadsheetGrid.svelte'
  import CalculationChart from './CalculationChart.svelte'
  import {calculationLimit,calculationLimitMessage,chartIssue,copyChart,newChart} from './calculation-draft'
  import type {SourceBinding,ChartContent} from './calculation-contract'
  import {patchSheet,saveChart} from './api'
  import ElementContent from './ElementContent.svelte'
  import WorkPresentation from './WorkPresentation.svelte'
  import StructuredPresentation from './StructuredPresentation.svelte'
  import KanbanEditor from './KanbanEditor.svelte'
  import TableSizePicker from './TableSizePicker.svelte'
  import TableEditor from './TableEditor.svelte'
  import TableOptions from './TableOptions.svelte'
  import {projectSources} from './project-sources.svelte'
  import {copyStructured,structuredIssue,tableReader,visibleRows} from './structured-content'
  import WorkFields from './WorkFields.svelte'
  import {editorDraft,reconcileEditor,reviewEditor,editorDirty,workIssue,submittedWork,elementCaption,workbenchNames,placementSize,copyWork,confirmedWork,type WorkDraft} from './work-draft'
  import {boundKey} from './navigation'

  import {captureDraft,currentDraftFields,restoreDraft,sameDraftInput,type DrawPlacementRecord,type DraftRecord} from './project-drafts'
  import type {ProjectDraftSession} from './project-draft-session.svelte'

  let {recovery,fromExpanded=false,initialElementId='',initialItemId='',initial,detail,scope,bindings,overlay,busy,publish,reload,expired,close}:{
    recovery?:ProjectDraftSession;fromExpanded?:boolean;initialElementId?:string;initialItemId?:string;initial:FocusDetail;detail:FocusDetail|undefined;scope:FocusScope;bindings:Record<string,string>
    overlay:boolean;busy:boolean;publish:(detail:FocusDetail)=>void;reload:()=>Promise<boolean>;expired:()=>void;close:()=>void
  }=$props()

  const owner=untrack(()=>({...scope}))
  const first=untrack(()=>initial)
  const starting=untrack(()=>first.elements.find(e=>e.id===initialElementId) ?? first.elements[0])
  let draft=$state(starting ? editorDraft(first.focus.id,starting) : undefined)
  let detached=$state(false), saving=$state(false), prompting=$state(false), message=$state('')
  let input=$state<HTMLTextAreaElement>(), keep=$state<HTMLButtonElement>()
  let port!:HTMLDivElement
  let pending:Promise<boolean>|undefined
  let decision:Promise<boolean>|undefined, resolve:((ok:boolean)=>void)|undefined
  let navigating=$state(false), live=true
  let drag:{id:number;x:number;y:number;left:number;top:number}|undefined
  let placing=$state(false),needsRefresh=$state(false),taskPending=$state(false)
  let rows=$derived(detail?.elements ?? first.elements)
  let extent=$derived(editorBounds(rows))
  let dirty=$derived(!!draft && editorDirty(draft))
  let hasInput=$derived(dirty || !!(draft && 'controls' in draft && draft.controls))
  // Retain only input written by this editor. A previous visit always requires review.
  let lastLocal=$state.raw<DraftRecord>()
  let retained=$derived(recovery?.records.find(r=>r.generation===recovery?.owner.generation &&
    r.projectId===owner.projectId && r.workspaceId===owner.workspaceId && r.focusId===draft?.focusId && r.elementId===draft?.elementId))
  let pendingRecovery=$derived(retained && retained!==lastLocal ? retained : undefined)
  function clearDraftRecord(){
    if(retained && !recovery?.discard(retained))return false
    lastLocal=undefined
    return true
  }
  function recoverInput(){
    if(!pendingRecovery || !draft || !recovery || !sameOwner() || !detail || overlay || busy)return
    const row=detail.elements.find(r=>r.id===draft?.elementId && r.focusId===first.focus.id)
    if(!row || row.locked)return
    try{
      const next=restoreDraft(pendingRecovery,recovery.owner,owner,editorDraft(first.focus.id,row))
      lastLocal=pendingRecovery
      draft=next
      message='Draft recovered. Review your input before applying.'
      void focusBody()
    }catch{message='Cannot restore this input onto the current Element. Review the retained changes.'}
  }
  $effect(()=>{
    if(!recovery || !draft || pendingRecovery || !sameOwner())return
    if(hasInput){
      const record=captureDraft(recovery.owner,owner,draft)
      untrack(()=>{
        if(lastLocal && sameDraftInput({...lastLocal,unconfirmed:undefined},record))return
        if(recovery?.save(record))lastLocal=recovery.records.find(r=>r.elementId===record.elementId && r.generation===record.generation)
      })
    }else if(lastLocal && retained===lastLocal && draft.revision===lastLocal.revision && !needsRefresh){
      untrack(clearDraftRecord)
    }else if(lastLocal && !dirty && retained===lastLocal && draft.revision!==lastLocal.revision){
      lastLocal=undefined
    }
  })
  function retainSubmission(target:NonNullable<typeof draft>){
    if(!recovery)return
    const record={...captureDraft(recovery.owner,owner,target),unconfirmed:true as const}
    if(recovery.save(record)){
      lastLocal=recovery.records.find(r=>r.elementId===target.elementId && r.generation===record.generation)
      return lastLocal
    }
  }
  let kindName=$derived(draft ? workbenchNames[draft.type] : '')
  let markStyle=$state(newDraw()),imageSource=$state<{id:string;width:number;height:number}>()
  let surface=$state<MarkSurface>(),visualOptions=$state<VisualOptions>(),visualPlane=$state<VisualOnPlane>()
  let choosingImage=$state(false),checkingImage=$state(false),cropMode=$state(false),sample=$state(0)
  let activeVisual=$derived(draft && 'visual' in draft ? draft.elementId : '')
  $effect(()=>{activeVisual;cropMode=false;sample=0})
  let adding=$state<NativeKind>('wb08.text')
  let workFields=$state<WorkFields>()
  let spreadsheet=$state<SpreadsheetGrid>(),chartEditor=$state<CalculationChart>()
  let sheetSelection=$state<SourceBinding>(),sheetCategory=$state<string>(),pasting=$state(false),chartSeed=$state<ChartContent>()
  function rememberSelection(b:SourceBinding,category:string|undefined){sheetSelection=b;sheetCategory=category}
  function currentChartSeed(){
    const chart=newChart()
    if(draft?.type==='wb03.table' && tableControls){
      const col=draft.structured.columns?.find(c=>c.id===tableControls?.colId)
      const numeric=col?.type==='integer' || col?.type==='decimal' || col?.type==='projection' &&
        sources.all?.()?.some(s=>s.id===col.attributeId && (s.valueType==='integer' || s.valueType==='decimal'))
      if(!col || !numeric)return undefined
      chart.series=[{label:col.name,color:'#3976a2',source:{kind:'table',elementId:draft.elementId,columnId:col.id}}]
    }else{
      if(draft?.type!=='wb05.spreadsheet' || sheetSelection?.elementId!==draft.elementId)return undefined
      chart.series=[{label:'Spreadsheet',color:'#3976a2',source:{...sheetSelection},categoryColumnId:sheetCategory}]
    }
    return chart
  }
  let kanban=$state<KanbanEditor>(),table=$state<TableEditor>()
  let optionsPanel=$state<TableOptions>()
  const sources=projectSources()
  const activeTableId=$derived(draft?.type==='wb03.table' ? draft.elementId : '')
  function initialTableControls(){
    if(draft?.type!=='wb03.table')return
    const value=draft.structured
    const read=tableReader(value,sources.all?.(),sources.resolved())
    const controls=$state({
      rowId:visibleRows(value,read)[0]?.id ?? '',
      colId:value.columns?.find(c=>c.type!=='projection')?.id ?? '',
      open:false
    })
    return controls
  }
  // Apply and source refreshes keep the active Table's cell and disclosure.
  let tableControls=$derived(activeTableId ? untrack(initialTableControls) : undefined)
  let writable=$derived(!pendingRecovery && !!draft && !placing && !needsRefresh && !detached && !draft.missing && !rows.find(r=>r.id===draft?.elementId)?.locked && !busy && !saving && !taskPending)
  let issue=$derived(!draft ? '' : draft.type==='wb08.text' ? (dirty && !draft.missing && !draft.conflict && !textCommand(draft) ? 'Text must contain valid Unicode within 16,384 UTF-8 bytes.' : '') : 'structured' in draft ? structuredIssue(draft.structured,draft.type,draft.saved) : 'visual' in draft ? visualIssue(draft.visual) : 'patch' in draft ? '' : 'chart' in draft ? chartIssue(draft.chart) : workIssue(draft))
  let valid=$derived(!issue)
  let canSave=$derived(writable && !checkingImage && !pasting && dirty && valid && !draft?.conflict)
  let ids=$state<string[]>(starting ? [starting.id] : [])
  let selected=$derived(selectedElements(rows,ids))
  let targetIds=$derived(new Set(selected.map(row=>row.id)))
  let taskWrite:Promise<boolean>|undefined
  let placeAt=$state<Point>()
  let placePress=$state<{pointerId:number;clientX:number;clientY:number;origin:Point;revision:number}>()
  let placementX=$state(0),placementY=$state(0),placementWidth=$state(480),placementHeight=$state(320)
  let coordinateRect=$derived({x:placementX,y:placementY,width:placementWidth,height:placementHeight})
  let drawBase=$state<number>()
  let retainedMark=$derived(recovery?.placements?.find(r=>r.generation===recovery?.owner.generation &&
    r.projectId===owner.projectId && r.workspaceId===owner.workspaceId && r.focusId===first.focus.id))
  function drawRecord(submitted:VisualPlacement|undefined=undefined):DrawPlacementRecord|undefined{
    if(!recovery || drawBase===undefined)return
    return {...recovery.owner,version:1,kind:'draw-placement',projectId:owner.projectId,workspaceId:owner.workspaceId,
      focusId:first.focus.id,revision:drawBase,style:$state.snapshot(markStyle),rect:{...coordinateRect},...(submitted?{submitted}:{})}
  }
  $effect(()=>{
    if(!placing || adding!=='wb04.draw' || !sameOwner())return
    const value=drawRecord()
    untrack(()=>{if(value && (!retainedMark || !sameDraftInput(value,retainedMark)))recovery?.save(value)})
  })
  function recoverMark(){
    if(!retainedMark || retainedMark.revision!==detail?.focus.revision || taskDisabled || !sameOwner())return
    const {style,rect,revision}=retainedMark
    drawBase=revision
    markStyle=structuredClone(style)
    placementX=rect.x;placementY=rect.y;placementWidth=rect.width;placementHeight=rect.height
    adding='wb04.draw';stopPlacement(true)
  }
  function discardMark(){
    if(retainedMark && !recovery?.discard(retainedMark))return false
    drawBase=undefined
    stopPlacement()
    return true
  }

  let placementRect=$derived(placeAt && (adding==='wb08.text' ? placePress && drawnTextRectangle(placePress.origin,placeAt) :
    {...placeAt,...(adding==='wb06.image' && imageSource?placementDimensions(imageSource.width,imageSource.height):placementSize[adding])}))
  let largerField=$state(false),roomy=$state(false)
  let previousScroll={x:0,y:0}
  async function setRoomy(next:boolean){
    if(roomy===next)return
    if(next)previousScroll={x:port.scrollLeft,y:port.scrollTop}
    stopPan()
    roomy=next
    await tick()
    port?.scrollTo(next?0:previousScroll.x,next?0:previousScroll.y)
  }
  let skipPlacementClick=false
  let cancelDeletion=$state<HTMLButtonElement>()
  let review=$state<{revision:number;ids:string[];count:number}>()
  let plane!:HTMLDivElement
  let grip=$state<{kind:Grip;id:number;control:HTMLElement;start:Point;row:NativeElement;ids:string[];targets:string[];revision:number}>()
  let preview=$state<ElementOperation>()
  let projected=$derived(rows.map(row=>previewElement(row,grip?.targets ?? [],preview)))
  let taskDisabled=$derived(!!pendingRecovery || !detail || overlay || busy || saving || prompting || detached || taskPending || needsRefresh || navigating)
  let uncertain:WorkDraft|undefined
  let visit=0
  export function interruptCompletion(){visit++}
  let beforeInput:TextRange|undefined
  function range():TextRange{return {start:input?.selectionStart ?? 0,end:input?.selectionEnd ?? 0}}
  function typeBody(value:string,caret:number){
    if(draft?.type!=='wb08.text')return
    const change=editRange(draft.body,value,beforeInput,caret)
    beforeInput=undefined
    draft={...draft,body:value,spans:replaceSpans(draft.spans,change,change.length)}
    message=''
  }
  function format(style:Marks,paragraph=false){
    if(draft?.type!=='wb08.text' || !writable || prompting || overlay)return
    const selection=range(),area=paragraph ? paragraphRange(draft.body,selection) : selection
    if(area.start===area.end){message='Select text to format.';void focusBody();return}
    const key=(Object.keys(style) as (keyof Marks)[])[0]
    if(key==='bold' || key==='italic' || key==='underline'){
      const covered=draft.spans.filter(s=>s[key]).reduce((sum,s)=>sum+Math.max(0,Math.min(s.end,area.end)-Math.max(s.start,area.start)),0)
      if(covered===area.end-area.start)style={[key]:undefined}
    }
    draft={...draft,spans:formatRange(draft.spans,area,style)}
    message=''
    void focusBody()
  }
  async function insertReference(id:string){
    if(draft?.type!=='wb08.text' || !writable || prompting || overlay)return
    const area=range()
    draft={...draft,body:draft.body.slice(0,area.start)+'\uFFFC'+draft.body.slice(area.end),spans:replaceSpans(draft.spans,area,1,{reference:id})}
    await focusBody()
    input?.setSelectionRange(area.start+1,area.start+1)
  }
  function point(event:PointerEvent):Point{
    const box=plane.getBoundingClientRect()
    return {x:event.clientX-box.left+extent.left,y:event.clientY-box.top+extent.top}
  }
  function stopGrip(){
    if(!grip)return
    const {control,id}=grip
    grip=undefined;preview=undefined
    if(control.hasPointerCapture(id))control.releasePointerCapture(id)
  }
  function beginGrip(e:PointerEvent,kind:Grip,row:NativeElement){
    if(!detail || taskDisabled || placing || review || drag || grip || !e.isPrimary || e.button!==0)return
    const targets=selected.some(r=>r.id===row.id) ? ids : [row.id]
    if(!taskAllowed(kind,rows,targets))return
    e.preventDefault();e.stopPropagation()
    ids=[...targets]
    const control=e.currentTarget as HTMLElement
    control.focus({preventScroll:true});control.setPointerCapture(e.pointerId)
    grip={kind,id:e.pointerId,control,start:point(e),row,ids:[...ids],targets:selectedElements(rows,ids).map(r=>r.id),revision:detail.focus.revision}
  }
  function updateGrip(e:PointerEvent){
    if(grip?.id!==e.pointerId)return
    preview=gestureOperation(grip.kind,grip.row,grip.ids,grip.start,point(e))
  }
  function finishGrip(e:PointerEvent){
    if(grip?.id!==e.pointerId)return
    updateGrip(e)
    const operation=preview,revision=grip.revision
    stopGrip()
    if(operation)void apply(operation,revision)
  }
  function cancelGrip(e:PointerEvent){if(grip?.id===e.pointerId)stopGrip()}
  function toggle(id:string){
    if(taskDisabled)return
    stopPlacement()
    review=undefined
    ids=ids.includes(id)?ids.filter(selected=>selected!==id):[...ids,id]
  }
  async function prepareCreation(){
    if(taskDisabled || review || pasting)return false
    await setRoomy(false)
    if(dirty && !await guard())return false
    return live && !overlay && !taskDisabled && sameOwner()
  }
  let workbenchControls:HTMLDivElement|undefined
  function cancelInsertion(){
    sizingTable=false
    workbenchControls?.querySelector<HTMLButtonElement>('[data-kind="'+adding+'"]')?.focus()
  }
  let sizingTable=$state(false),rowCount=$state(2),columnCount=$state(2)
  async function insertTable(){
    if(!sizingTable || !await prepareCreation())return
    const op=tableInsertion(port.scrollLeft+extent.left+24,port.scrollTop+extent.top+24,rowCount,columnCount,adding==='wb05.spreadsheet'?adding:'wb03.table')
    if(!op)return
    sizingTable=false
    apply(op)
  }
  async function armPlacement(kind:NativeKind){
    if(kind==='wb03.table' || kind==='wb05.spreadsheet'){
      if(sizingTable && kind===adding){sizingTable=false;return}
      stopPlacement()
      if(await prepareCreation()){adding=kind;rowCount=2;columnCount=2;sizingTable=true}
      return
    }
    sizingTable=false
    if(placing && adding===kind){if(kind==='wb04.draw')discardMark();else stopPlacement();return}
    if(kind==='wb04.draw' && retainedMark){message='Review the retained Draw placement.';return}
    stopPlacement()
    if(await prepareCreation()){
      if(kind==='wb04.draw')drawBase=detail?.focus.revision
      chartSeed=kind==='wb02.chart'?currentChartSeed():undefined
      adding=kind
      imageSource=undefined
      message=''
      stopPlacement(true)
    }
  }
  function chooseImage(id:string,width:number,height:number){
    imageSource={id,width,height}
    const size=placementDimensions(width,height)
    placementWidth=size.width;placementHeight=size.height
  }
  function placeVisual(value:VisualPlacement,revision=detail?.focus.revision){
    if(!placing || choosingImage)return
    const issue=visualIssue(value)
    if(issue || !legalTextRectangle(value.rect)){message=issue || 'Choose a rectangle inside the composition bounds.';return}
    if('draw' in value && drawBase!==detail?.focus.revision){stopPlacement();message='The Focus changed. Review the Draw placement.';return}
    const submitted='draw' in value ? drawRecord(value) : undefined
    const stored=submitted && recovery?.save(submitted)
    stopPlacement()
    if('draw' in value)apply({action:'create',type:'wb04.draw',...value},revision,stored && stored.kind==='draw-placement' ? stored : undefined)
    else apply({action:'create',type:'wb06.image',...value},revision)
  }
  async function placeByCoordinates(){
    const rect={...coordinateRect},kind=adding
    if(!await prepareCreation())return
    if(kind==='wb04.draw'){
      const mark=makeMark(markStyle,[{x:rect.x,y:rect.y},{x:rect.x+rect.width,y:rect.y+rect.height}])
      if(mark)placeVisual(mark)
      return
    }
    if(kind==='wb06.image'){
      if(imageSource)placeVisual({rect:{...placementDimensions(imageSource.width,imageSource.height),x:rect.x,y:rect.y},image:newImage(imageSource.id)})
      return
    }
    stopPlacement()
    if(kind==='wb08.text'){
      if(legalTextRectangle(rect))apply({action:'create',type:kind,rect})
    }else apply({action:'create',type:kind,x:rect.x,y:rect.y,...(kind==='wb02.chart' && chartSeed?{chart:chartSeed}:{})})
  }
  function stopPlacement(armed=false){
    surface?.cancel()
    const id=placePress?.pointerId
    placePress=undefined
    placing=armed
    placeAt=undefined
    if(id!==undefined && port.hasPointerCapture(id))port.releasePointerCapture(id)
  }
  async function reviewDelete(){
    if(!detail || taskDisabled || !taskAllowed('delete',rows,ids))return
    review={revision:detail.focus.revision,ids:[...ids],count:selected.length}
    await tick()
    if(review && !overlay)cancelDeletion?.focus()
  }
  function acceptRefresh(latest:FocusDetail){
    const original=uncertain
    const row=original && latest.elements.find(e=>e.id===original.elementId)
    if(original && row && 'work' in row && confirmedWork(original,row)){
      workFields?.acceptIds(row.work.items ?? [])
      clearDraftRecord()
      draft=editorDraft(original.focusId,row)
    }
    else reconcileSelection(latest)
    uncertain=undefined
    needsRefresh=false
  }
  function reconcileSelection(latest:FocusDetail|undefined){
    if(draft)draft=reconcileEditor(draft,latest)
    if(latest && (!draft || draft.missing && !editorDirty(draft) && (!initialElementId || !latest.elements.length))){
      const next=latest.elements[0]
      draft=next ? editorDraft(first.focus.id,next) : undefined
      ids=next ? [next.id] : []
    }
  }
  async function refreshDetail(){
    try{
      if(!await inspectOwner(true))return false
      const latest=await focusV1.detail(scope,first.focus.id)
      if(!sameOwner())return false
      publish(latest)
      acceptRefresh(latest)
      ids=ids.filter(id=>latest.elements.some(r=>r.id===id))
      needsRefresh=false
      return true
    }catch(error){
      if(error instanceof RequestError && error.status===401)expired()
      if(error instanceof RequestError && error.status===404 && sameOwner()){detached=true;if(draft)draft={...draft,missing:true}}
      return false
    }
  }
  function apply(op:ElementOperation,revision=detail?.focus.revision,submittedMark:DrawPlacementRecord|undefined=undefined){
    if(!detail || revision===undefined || taskDisabled || !sameOwner())return
    review=undefined
    if(detail.focus.revision!==revision){message='The composition changed. Review the Task again.';return}
    if(op.action!=='create' && !taskAllowed(op.action,rows,op.ids))return
    if((op.action==='delete' || op.action==='lock') && dirty && selectedElements(rows,op.ids).some(r=>r.id===draft?.elementId)){
      message='Save or discard your '+kindName+' changes before this Task.';return
    }
    const command={...op,focusId:first.focus.id,revision}
    const oldIds=new Set(rows.map(r=>r.id))
    const visitAtStart=visit
    taskPending=true
    async function focusBodyAfterTask(){
      await tick()
      if(!overlay && visit===visitAtStart && sameOwner())await focusBody()
    }
    async function writeTask(){
      try{
        const saved=await changeElements(scope,command)
        if(!sameOwner())return false
        if(submittedMark && recovery){recovery.discard(submittedMark);drawBase=undefined}
        publish(saved)
        const added=saved.elements.filter(r=>!oldIds.has(r.id))
        ids=added.length ? added.map(r=>r.id) : ids.filter(id=>saved.elements.some(r=>r.id===id))
        const next=added[0] ?? saved.elements.find(r=>r.id===draft?.elementId) ?? saved.elements[0]
        if(!dirty && next && next.id!==draft?.elementId){
          draft=editorDraft(first.focus.id,next)
          if(op.action==='create')largerField=false
          await tick()
          revealElement(next)
          if(op.action==='create'){
            taskPending=false
            await focusBodyAfterTask()
          }
        }else reconcileSelection(saved)
        if(!ids.length && draft)ids=[draft.elementId]
        if(!saved.elements.length && !dirty)await focusBodyAfterTask()
        message='';return true
      }catch(error){
        if(!sameOwner())return false
        if(error instanceof RequestError && error.status===401){expired();return false}
        if(calculationLimit(error)){message=calculationLimitMessage;return false}
        needsRefresh=true
        message='Task was not confirmed. Review the refreshed composition before trying again.'
        await refreshDetail()
        return false
      }
    }
    taskWrite=writeTask().finally(()=>{taskPending=false;taskWrite=undefined})
  }
  $effect(()=>{
    const revision=detail?.focus.revision
    if(placePress && revision!==placePress.revision)untrack(()=>stopPlacement())
    if(grip && revision!==grip.revision)untrack(stopGrip)
    if(review && revision!==review.revision)untrack(()=>{review=undefined;message='Composition changed. Review deletion again.'})
  })
  function sameOwner(){
    return live && owner.projectId===scope.projectId && owner.environmentRevision===scope.environmentRevision && owner.workspaceId===scope.workspaceId
  }
  $effect(()=>{
    const latest=detail, currentScope=scope
    untrack(()=>{
      if(currentScope.workspaceId!==owner.workspaceId || !sameOwner())detached=true
      else reconcileSelection(latest)
    })
  })
  onMount(()=>{
    if(starting)revealElement(starting)
    if(!overlay)void focusBody()
  })
  onDestroy(()=>{live=false;resolve?.(false)})
  export function hasDraft(){return hasInput}
  export function resolving(){return pasting || navigating || prompting || saving || taskPending}
  export function origin(){port?.scrollTo(-extent.left-24,-extent.top-24)}
  export function stopPan(keepImagePicker=false){
    spreadsheet?.cancelGesture()
    kanban?.cancelGesture()
    visualPlane?.cancel()
    stopGrip()
    stopPlacement(keepImagePicker && placing && adding==='wb06.image' && !overlay)
    review=undefined
    const id=drag?.id
    drag=undefined
    if(id!==undefined && port?.hasPointerCapture(id))port.releasePointerCapture(id)
  }
  function startPan(event:PointerEvent){
    if(placing && (adding==='wb04.draw' || adding==='wb06.image' && (choosingImage || !imageSource)))return
    if(placing && detail && !taskDisabled && !placePress && event.isPrimary && event.button===0 && !overlay){
      skipPlacementClick=false
      event.preventDefault()
      port.focus({preventScroll:true})
      placeAt=point(event)
      placePress={pointerId:event.pointerId,clientX:event.clientX,clientY:event.clientY,origin:placeAt,revision:detail.focus.revision}
      port.setPointerCapture(event.pointerId)
      return
    }
    if(grip || drag || overlay || !event.isPrimary || event.button!==0 || (event.target!==port && !(event.target instanceof HTMLElement && event.target.classList.contains('plane'))))return
    port.focus({preventScroll:true})
    port.setPointerCapture(event.pointerId)
    drag={id:event.pointerId,x:event.clientX,y:event.clientY,left:port.scrollLeft,top:port.scrollTop}
  }
  function transfer(event:FocusEvent|PointerEvent){
    if(placePress && event.target!==port)stopPlacement()
    if(grip && event.target!==grip.control)stopGrip()
    if(drag && event.target!==port)stopPan()
  }
  function pan(event:PointerEvent){
    if(placing && adding!=='wb04.draw' && event.isPrimary){
      if(adding==='wb08.text'){if(placePress?.pointerId===event.pointerId)placeAt=point(event)}
      else {
        if(placementAction(placePress,event)==='drag')stopPlacement(true)
        if(!placePress)placeAt=point(event)
      }
    }
    if(drag?.id===event.pointerId)port.scrollTo(drag.left+drag.x-event.clientX,drag.top+drag.y-event.clientY)
  }
  function endPan(event:PointerEvent){
    const action=placementAction(placePress,event)
    if(action==='cancel')stopPlacement()
    else if(event.type==='pointerup' && placePress?.pointerId===event.pointerId){
      const {origin,revision}=placePress
      skipPlacementClick=true
      if(adding==='wb08.text'){
        const rect=drawnTextRectangle(origin,point(event))
        const commit=action==='drag' && legalTextRectangle(rect)
        stopPlacement(!commit)
        if(commit)apply({action:'create',type:adding,rect},revision)
      }else if(adding==='wb06.image' && imageSource){
        if(action==='place')placeVisual({rect:{x:Math.round(origin.x),y:Math.round(origin.y),...placementDimensions(imageSource.width,imageSource.height)},image:newImage(imageSource.id)},revision)
        else stopPlacement(true)
      }else{
        stopPlacement(action!=='place')
        if(action==='place')apply({action:'create',type:adding,x:Math.round(origin.x),y:Math.round(origin.y),...(adding==='wb02.chart' && chartSeed?{chart:chartSeed}:{})},revision)
      }
    }
    if(drag?.id===event.pointerId)stopPan()
  }
  function keyboard(event:KeyboardEvent){
    if(event.target!==port || event.isComposing || event.defaultPrevented || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey)return
    const key=boundKey(event.key,bindings)
    if(['ArrowLeft','ArrowRight','ArrowUp','ArrowDown'].includes(key)){
      event.preventDefault()
      port.scrollBy(key==='ArrowLeft'?-80:key==='ArrowRight'?80:0,key==='ArrowUp'?-80:key==='ArrowDown'?80:0)
    }
  }
  function revealElement(row:NativeElement){
    const rect=row.type==='wb04.draw'?visualBounds(row,rows):row.rect
    port.scrollTo(rect.x-extent.left-24,rect.y-extent.top-24)
  }
  async function focusBody(){
    await tick()
    if(!sameOwner() || overlay)return
    if(!draft){port?.focus({preventScroll:true});return}
    if(draft.type==='wb08.text')input?.focus({preventScroll:true})
    else if(draft.type==='wb01.kanban')kanban?.focusField()
    else if(draft.type==='wb03.table')table?.focusField()
    else if(draft.type==='wb05.spreadsheet')spreadsheet?.focusField()
    else if(draft.type==='wb02.chart')chartEditor?.focusField()
    else if('visual' in draft)visualOptions?.focusField()
    else workFields?.focusField()
  }
  async function inspectOwner(refresh:boolean){
    const latest=await readProjects()
    if(!live)return false
    if(!sameOwner() || latest.environment.projectId!==owner.projectId || latest.environment.revision!==owner.environmentRevision ||
        latest.workspaces?.selected!==owner.workspaceId){
      detached=true
      return false
    }
    if(refresh && latest.workspaces.revision!==scope.workspaceRevision){
      if(!await reload())return false
      await tick()
    }
    return sameOwner()
  }
  function moveCard(cardId:string,destination:string,index:number,sourceRevision:number,destinationRevision:number){
    if(taskDisabled || dirty || draft?.type!=='wb01.kanban' || !detail || !sameOwner())return
    const source=draft.elementId,owner=visit
    const from=rows.find(e=>e.id===source),to=rows.find(e=>e.id===destination)
    if(from?.type!=='wb01.kanban' || to?.type!=='wb01.kanban' || from.locked || to.locked ||
        from.contentRevision!==sourceRevision || to.contentRevision!==destinationRevision){
      message='The columns changed. Review the destination again.';return
    }
    draft.controls={cardId,destination,destinationRevision,position:String(index+1)}
    const submitted=retainSubmission(draft) ?? retained
    taskPending=true
    async function transfer(){
      try{
        const saved=await transferCard(scope,first.focus.id,source,sourceRevision,destination,destinationRevision,cardId,index)
        if(!sameOwner())return false
        publish(saved);reconcileSelection(saved);message='Card transferred.';return true
      }catch(error){
        if(!sameOwner())return false
        if(error instanceof RequestError && error.status===401){expired();return false}
        needsRefresh=true
        if(!await refreshDetail()){message='Could not confirm the card location.';return false}
        await tick()
        const owners=rows.filter(e=>e.type==='wb01.kanban' && e.structured.cards?.some(c=>c.id===cardId))
        const arrived=owners.length===1 && owners[0].id===destination
        message=arrived?'Card is in the destination column.':'Transfer was not confirmed. Review the current card location.'
        return arrived
      }
    }
    taskWrite=transfer().then(async ok=>{
      if(ok && submitted){
        if(draft?.type==='wb01.kanban' && draft.elementId===source)delete draft.controls
        recovery?.discard(submitted)
      }
      if(!ok || !sameOwner() || owner!==visit || overlay)return ok
      await tick()
      const column=rows.find(e=>e.id===destination)
      if(column?.type!=='wb01.kanban' || !column.structured.cards?.some(c=>c.id===cardId))return ok
      draft=editorDraft(first.focus.id,column)
      ids=[column.id]
      taskPending=false
      await tick()
      const current=()=>sameOwner() && owner===visit && !overlay && draft?.elementId===destination
      if(current()){
        if(!roomy)port.scrollTo(column.rect.x-extent.left-24,column.rect.y-extent.top-24)
        await kanban?.focusCard(cardId,current)
      }
      return ok
    }).finally(()=>{taskPending=false;taskWrite=undefined})
  }
  async function write(){
    const target=draft
    if(!target || pendingRecovery || !sameOwner() || detached || busy || overlay || target.missing || target.conflict || !dirty ||
        rows.find(r=>r.id===target.elementId)?.locked)return false
    message=''
    try{
      let saved:FocusDetail
      if(target.type==='wb08.text'){
        const command=textCommand(target)
        if(!command)return false
        retainSubmission(target)
        saved=await focusV1.text(scope,command)
      }else if('patch' in target){
        retainSubmission(target)
        saved=await patchSheet(scope,target.focusId,target.elementId,target.revision,target.patch)
      }else if('chart' in target){
        if(chartIssue(target.chart))return false
        retainSubmission(target)
        saved=await saveChart(scope,target.focusId,target.elementId,target.revision,copyChart(target.chart))
      }else if('visual' in target){
        if(visualIssue(target.visual))return false
        retainSubmission(target)
        saved=await focusV1.visual(scope,visualChange(target))
      }else if('structured' in target){
        if(structuredIssue(target.structured,target.type,target.saved))return false
        const converted=target.convertedColumns.filter(id=>{
          const old=target.saved.columns?.find(c=>c.id===id),col=target.structured.columns?.find(c=>c.id===id)
          return old && col && old.type!==col.type
        })
        retainSubmission(target)
        saved=await saveStructured(scope,target.focusId,target.elementId,target.revision,copyStructured(target.structured,target.type),converted)
      }else{
        if(workIssue(target))return false
        retainSubmission(target)
        saved=await saveWorkContent(scope,target.focusId,target.elementId,target.revision,submittedWork(target.work))
      }
      if(!sameOwner())return false
      const row=saved.elements.find(e=>e.id===target.elementId && e.type===target.type)
      if(!row || saved.focus.id!==target.focusId)return false
      publish(saved)
      if(row.type==='wb09.list')workFields?.acceptIds(row.work.items ?? [])
      clearDraftRecord()
      draft=editorDraft(target.focusId,row)
      message=kindName+' saved.'
      return true
    }catch(error){
      if(!live)return false
      if(error instanceof RequestError && error.status===401){expired();return false}
      // Core rejects an over-budget change before committing. Keep the current
      // draft editable and reserve receipt recovery for uncertain outcomes.
      if(calculationLimit(error)){message=calculationLimitMessage;return false}
      if(!(error instanceof RequestError) || error.status>=500){
        if('work' in target)uncertain={...target,work:copyWork(target.work)}
        needsRefresh=true
      }
      message='Could not save '+kindName+'. Your draft is available here.'
      if(error instanceof RequestError && error.status===404 && draft)draft={...draft,missing:true}
      if(!(error instanceof RequestError) || error.status!==404){
        try{
          if(await inspectOwner(true)){
            const latest=await focusV1.detail(scope,target.focusId)
            if(sameOwner()){
              publish(latest)
              acceptRefresh(latest)
              const element=latest.elements.find(row=>row.id===draft?.elementId)
              message=element?.locked ? 'This Element is locked. Unlock it to save your draft.' :
                draft && editorDirty(draft) ? 'Your draft is available. Review the current content and references before saving again.' : 'Saved content confirmed on refresh.'
            }
          }
        }catch(recovery){
          if(recovery instanceof RequestError && recovery.status===401)expired()
          if(recovery instanceof RequestError && recovery.status===404 && draft)draft={...draft,missing:true}
        }
      }
      return false
    }
  }
  function answer(ok:boolean){
    prompting=false
    resolve?.(ok)
    resolve=undefined
    decision=undefined
  }
  function save(){
    if(pending)return pending
    saving=true
    pending=write().finally(()=>{saving=false;pending=undefined})
    return pending
  }
  function submit(finish=false){
    if(overlay || saving || checkingImage || pasting || taskPending || navigating && !prompting || (!dirty && !finish))return
    stopPan()
    if(finish && !dirty && draft && 'controls' in draft && draft.controls){
      if(!clearDraftRecord())return
      delete draft.controls
    }
    const owner=visit
    return finishEditorSave(dirty ? save() : Promise.resolve(true),()=>({live:live && sameOwner(),overlay:overlay || owner!==visit,prompting,finish,answer,close,focusBody}))
  }
  function cancelEditor(){
    if(overlay || saving || pasting || prompting || navigating || taskPending)return
    stopPan()
    if(!clearDraftRecord() || drawBase!==undefined && !discardMark())return
    if(draft)draft=reviewEditor(draft,false)
    close()
  }
  async function toggleLargerField(){
    const selection=range(),direction=input?.selectionDirection
    largerField=!largerField
    await focusBody()
    input?.setSelectionRange(selection.start,selection.end,direction ?? 'none')
  }
  async function guard(){
    const owner=visit
    stopPan()
    if(spreadsheet && !await spreadsheet.finishInput())return false
    if(taskWrite && !await taskWrite)return false
    if(pending && !await pending)return false
    if(!live || overlay || owner!==visit)return false
    if(!hasInput)return true
    if(!decision){
      decision=new Promise(done=>{resolve=done})
      prompting=true
      void inspectOwner(false).catch(error=>{if(error instanceof RequestError && error.status===401)expired()})
      await tick()
      if(live && !overlay)keep?.focus()
    }
    return decision ?? false
  }
  export async function park(){
    if(navigating || prompting || grip || placing && adding!=='wb04.draw' || checkingImage || choosingImage){
      message='Finish or cancel the active operation before leaving this workspace.'
      return false
    }
    if(!await finishWrites() || !live || !sameOwner())return false
    if(placing && adding==='wb04.draw'){
      const placement=drawRecord()
      if(!placement || !recovery?.save(placement))return false
    }
    if(!draft || !hasInput)return true
    if(pendingRecovery || !recovery)return false
    const input=captureDraft(recovery.owner,owner,draft)
    if(lastLocal?.unconfirmed)input.unconfirmed=true
    return !!recovery.save(input)
  }
  export function prepareDeparture(){return navigating ? Promise.resolve(false) : guard()}
  export function finishWrites(){return taskWrite ?? pending ?? spreadsheet?.finishInput() ?? Promise.resolve(true)}
  function discard(){
    if(!clearDraftRecord())return
    if(draft)draft=reviewEditor(draft,false)
    answer(true)
  }
  async function navigate(elementId:string|undefined=undefined){
    if(navigating || prompting)return
    navigating=true
    try{
      if(!await guard() || !live)return
      if(!elementId){close();return}
      const next=detail?.elements.find(row=>row.id===elementId)
      if(!next || !sameOwner() || detached)return
      await setRoomy(false)
      draft=editorDraft(first.focus.id,next)
      ids=[elementId]
      message=''
      await tick()
      revealElement(next)
      void focusBody()
    }finally{navigating=false}
  }
  export function escape(repeat:boolean){
    if(repeat || saving || taskPending)return true
    if(spreadsheet?.cancelGesture() || visualPlane?.cancel() || surface?.cancel() || kanban?.cancelGesture() || workFields?.cancelRemoval() || optionsPanel?.cancelReview())return true
    if(sizingTable)cancelInsertion()
    else if(grip || placing || review)stopPan()
    else if(drag)stopPan()
    else if(prompting){answer(false);void focusBody()}
    else if(optionsPanel?.closeOptions())return true
    else void navigate()
    return true
  }
</script>

<!-- A native file chooser blurs the window before its file input receives change. -->
<svelte:window onblur={()=>stopPan(true)} onfocusin={transfer} onpointerdowncapture={transfer}/>
<section class="focus-editor" class:fromExpanded aria-label="Focus Editor">
  {#snippet bodyField()}
    <textarea class="text-input" bind:this={input} data-role={'edit-text-'+draft?.elementId} aria-label="Text body" value={draft?.type==='wb08.text' ? draft.body : ''}
      onbeforeinput={()=>beforeInput=range()} oninput={e=>typeBody(e.currentTarget.value,e.currentTarget.selectionStart)}
      readonly={!writable || prompting || overlay}></textarea>
  {/snippet}
  <div class="editor-bar">
    <button onclick={()=>navigate()}>‹ {fromExpanded?'Expanded Focus':'Workspace'}</button>
    <h2>Focus Editor{#if detail?.focus.name} · {detail.focus.name}{/if}</h2>
    <span>{kindName}</span>
    <EditorActions apply={()=>submit()} done={()=>submit(true)} cancel={cancelEditor} canApply={canSave}
      canFinish={!pasting && !checkingImage && !needsRefresh && !draft?.conflict && !detached && !draft?.missing && (!dirty || canSave)}
      disabled={busy || saving || pasting || taskPending || navigating || prompting || overlay || !!review}/>
  </div>
  {#if recovery?.notice || pendingRecovery || retainedMark && (!placing || adding!=='wb04.draw') || hasInput && !recovery}
    <div class="draft-recovery" aria-label="Workbench draft recovery">
      {#if hasInput && !recovery}<p role="status">Draft recovery is unavailable until the primary confirms this tab and profile. Keep the editor open.</p>{/if}
      {#if recovery?.notice}<p role="status">{recovery.notice}</p>{/if}
      {#if retainedMark && (!placing || adding!=='wb04.draw')}
        <p>Retained Draw placement at Focus revision {retainedMark.revision}.</p>
        {#if retainedMark.submitted}<p>The placement was submitted. Check the Focus before drawing again.</p>{/if}
        <details><summary>Placement input</summary><pre>{JSON.stringify(retainedMark.submitted ?? {style:retainedMark.style,rect:retainedMark.rect},null,2)}</pre></details>
        {#if retainedMark.revision===detail?.focus.revision}<button disabled={taskDisabled || dirty} onclick={recoverMark}>Recover Draw controls</button>{/if}
        <button disabled={overlay || busy || taskPending} onclick={discardMark}>Discard Draw placement</button>
      {/if}
      {#if pendingRecovery}
        {#if pendingRecovery.unconfirmed}<p>The previous change was unconfirmed. Review the current saved content before applying again.{#if pendingRecovery.kind==='wb01.kanban'} For a card transfer, check both columns.{/if}</p>{/if}
        <p>Retained input for {kindName} at revision {pendingRecovery.revision}.</p>
        {#if !draft || draft.missing || draft.type!==pendingRecovery.kind || draft.revision!==pendingRecovery.revision}
          <p>The target changed. Review and copy the retained input before discarding it.</p>
          {@const current=detail?.elements.find(row=>row.id===pendingRecovery?.elementId && row.type===pendingRecovery?.kind)}
          {#if current}
            <details><summary>Current saved {kindName} · revision {current.contentRevision}</summary>
              <pre>{JSON.stringify(currentDraftFields(editorDraft(first.focus.id,current)),null,2)}</pre>
            </details>
          {/if}
        {:else}<button disabled={overlay || busy || !detail || rows.find(r=>r.id===draft?.elementId)?.locked} onclick={recoverInput}>Recover draft</button>{/if}
        <details><summary>Retained input</summary><pre>{JSON.stringify(pendingRecovery.edits,null,2)}</pre></details>
        <button disabled={busy || overlay} onclick={clearDraftRecord}>Discard retained draft</button>
      {/if}
    </div>
  {/if}
  <aside class="editor-rail" aria-label="Editor tools">
    <section class="rail-panel" aria-labelledby="editor-tasks">
      <h3 id="editor-tasks">Tasks</h3>
      <div class="rail-scroll">
        <ElementTasks {rows} {ids} disabled={taskDisabled || !!review} {apply} {reviewDelete}/>

        <button onclick={origin}>Return to origin</button>
      </div>
    </section>
    <section class="rail-panel" aria-labelledby="editor-elements">
      <h3 id="editor-elements">Elements</h3>
      <div class="rail-scroll">
        <fieldset class="placement-controls" disabled={taskDisabled || !!review}>
          <legend>Add Element</legend>
          <div class="workbenches" bind:this={workbenchControls} role="group" aria-label="Choose Workbench for placement">
            {#each Object.entries(workbenchNames) as [kind,name]}
              <button data-kind={kind} aria-pressed={(kind==='wb03.table' || kind==='wb05.spreadsheet') ? sizingTable && kind===adding : placing && kind===adding} onclick={()=>armPlacement(kind as NativeKind)}>{name}</button>
            {/each}
          </div>
          {#if placing && adding==='wb02.chart' && chartSeed}<CalculationChart chart={chartSeed} preview focusId={first.focus.id} elements={rows}/>{/if}
          {#if placing && adding==='wb04.draw'}<DrawStyle bind:draw={markStyle} chooseKind/>{/if}
          {#if placing && adding==='wb06.image'}<ImagePicker bind:checking={choosingImage} choose={chooseImage} disabled={taskDisabled}/>{/if}
          {#if placing}<span role="status">{adding==='wb04.draw'?'Draw a mark on the plane.':adding==='wb06.image' && !imageSource?'Choose an image.':adding==='wb08.text'?'Drag to draw a Text box.':'Click the placement point.'}</span>
            <button onclick={()=>adding==='wb04.draw'?discardMark():stopPlacement()}>Cancel placement</button>{/if}
          {#if sizingTable}
            <TableSizePicker sheet={adding==='wb05.spreadsheet'} label={adding==='wb05.spreadsheet'?'Insert Spreadsheet':'Insert Table'} bind:rowCount bind:columnCount choose={insertTable} disabled={taskDisabled}/>
            <button onclick={cancelInsertion}>Cancel insertion</button>
          {/if}
          {#if adding!=='wb03.table' && adding!=='wb05.spreadsheet'}<details>
            <summary>Place by coordinates</summary>
            <label>X <input type="number" bind:value={placementX}/></label>
            <label>Y <input type="number" bind:value={placementY}/></label>
            {#if adding==='wb08.text' || adding==='wb04.draw'}
              <label>Width <input type="number" min="1" bind:value={placementWidth}/></label>
              <label>Height <input type="number" min="1" bind:value={placementHeight}/></label>
            {/if}
            <button disabled={adding==='wb04.draw' || adding==='wb06.image' ? !placing || adding==='wb06.image' && (choosingImage || !imageSource) || !legalTextRectangle(coordinateRect) : adding==='wb08.text' ? !legalTextRectangle(coordinateRect) : !Number.isInteger(placementX) || !Number.isInteger(placementY)} onclick={placeByCoordinates}>Place {workbenchNames[adding]}</button>
          </details>{/if}
        </fieldset>
        <div class="element-list" role="group" aria-label="Element selection">
          {#each rows as element,index (element.id)}
            <div class="element-choice"><input type="checkbox" aria-label={'Select '+elementCaption(element,index)+' for Tasks'} checked={ids.includes(element.id)} disabled={taskDisabled} onchange={()=>toggle(element.id)}/>
              <button aria-current={element.id===draft?.elementId?'true':undefined} disabled={saving || prompting || detached || taskPending}
                onclick={()=>{if(element.id!==draft?.elementId)void navigate(element.id);else {ids=[element.id];void focusBody()}}}>{elementCaption(element,index)}{element.locked?' · locked':''}{element.groupId?' · grouped':''}</button></div>
          {/each}
        </div>
        {#if draft?.type==='wb08.text'}<button aria-pressed={largerField} onclick={toggleLargerField}>Larger Text field</button>
          <TextTools disabled={!writable || prompting || overlay} {format} insert={insertReference}/>
        {:else if draft && 'visual' in draft && rows.some(e=>e.id===draft?.elementId)}
          {#key draft.elementId}<VisualOptions bind:this={visualOptions} bind:checking={checkingImage} bind:draft bind:cropMode bind:sample {rows} row={rows.find(r=>r.id===draft?.elementId)!}
            disabled={!writable || prompting || overlay || !!draft.conflict}/>{/key}
        {:else if draft?.type==='wb03.table' && tableControls}
          {#key draft.elementId}<TableOptions bind:this={optionsPanel} bind:draft bind:rowId={tableControls.rowId}
            bind:colId={tableControls.colId} bind:open={tableControls.open} returnToGrid={()=>table?.returnFromOptions()}
            disabled={!writable || prompting || overlay || !!draft.conflict}/>{/key}
        {:else if draft?.type==='wb01.kanban'}<button aria-pressed={roomy} onclick={()=>setRoomy(!roomy)}>Larger authoring area</button>{/if}
      </div>
    </section>
  </aside>
  <!-- The native scroll region takes focus for keyboard panning and captures pointer drags on its background. -->
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
  <div class="edit-port" class:roomy={roomy && draft?.type==='wb01.kanban'} role="region" aria-label="Element composition" data-role="editor-port" tabindex="0" bind:this={port}
    onclickcapture={e=>{if(skipPlacementClick && e.detail){skipPlacementClick=false;e.preventDefault();e.stopPropagation()}}}
    onkeydown={keyboard} onpointerdown={e=>{skipPlacementClick=false;startPan(e)}} onpointermove={pan} onpointerleave={()=>{if(!placePress)placeAt=undefined}} onpointerup={endPan} onpointercancel={endPan} onlostpointercapture={endPan}>
    <div class="plane" class:placing bind:this={plane} style:width={extent.width+'px'} style:height={extent.height+'px'}>
      {#if !rows.length}<p class="empty-composition">No Elements. Choose a Workbench to add one.</p>{/if}
      {#each projected as element (element.id)}
        <div class="element-box" class:graphic={'draw' in element || 'image' in element} class:active={element.id===draft?.elementId} data-element={element.id} style:left={element.rect.x-extent.left+'px'} style:top={element.rect.y-extent.top+'px'}
          style:width={element.rect.width+'px'} style:height={element.rect.height+'px'} style:transform={element.rotation ? 'rotate('+element.rotation+'deg)' : undefined} class:target={targetIds.has(element.id)}>
          <div class="grips">
            {#each ['move','resize','rotate'] as kind}
              <button type="button" tabindex="-1" aria-label={kind+' '+workbenchNames[element.type]} title={kind+' '+workbenchNames[element.type]} class={kind}
                disabled={taskDisabled || !taskAllowed(kind as Grip,rows,selected.some(r=>r.id===element.id)?ids:[element.id])}
                onpointerdown={e=>beginGrip(e,kind as Grip,element)} onpointermove={updateGrip} onpointerup={finishGrip}
                onpointercancel={cancelGrip} onlostpointercapture={cancelGrip}>{kind==='move'?'✥':kind==='resize'?'↘':'↻'}</button>
            {/each}
          </div>
          {#if draft && element.id===draft.elementId}
            {#if draft?.type==='wb08.text' && !largerField}
              <div class="in-box" class:formatted={draft.spans.length>0}>
                {@render bodyField()}
                {#if draft.spans.length}<div class="text-preview" aria-label="Formatted Text"><ElementText body={draft.body} spans={draft.spans}/></div>{/if}
              </div>
            {:else if 'patch' in draft && 'sheet' in element}
              <div class="structured-box"><SpreadsheetGrid bind:this={spreadsheet} {element} bind:draft bind:pasting elements={rows} initialSelection={rememberSelection} disabled={!writable || prompting || overlay || !!draft.conflict}/></div>
            {:else if 'chart' in draft}
              <div class="structured-box"><CalculationChart bind:this={chartEditor} bind:controls={draft.controls} bind:chart={draft.chart} editable elements={rows} focusId={draft.focusId} elementId={draft.elementId} revision={draft.revision} saved={draft.saved} disabled={!writable || prompting || overlay || !!draft.conflict}/></div>
            {:else if 'visual' in draft}
              <VisualOnPlane bind:this={visualPlane} bind:draft row={element} rows={projected} compositionRevision={detail?.focus.revision} {point} {cropMode} {sample}
                disabled={!writable || prompting || overlay || !!draft.conflict || placing || !!grip}/>
            {:else if 'structured' in draft}
              <div class="structured-box">
                {#if draft?.type==='wb01.kanban'}
                  <KanbanEditor bind:this={kanban} bind:draft {rows} {dirty} disabled={!writable || prompting || overlay || !!draft?.conflict} transfer={moveCard}/>
                {:else if tableControls}<TableEditor bind:this={table} bind:draft bind:rowId={tableControls.rowId}
                  bind:colId={tableControls.colId} open={tableControls.open} activateOptions={column=>optionsPanel?.activate(column)}
                  cancelReview={()=>optionsPanel?.cancelReview()} disabled={!writable || prompting || overlay || !!draft.conflict}/>{/if}
              </div>
            {:else}
              <div class="text-preview">{#if draft?.type==='wb08.text'}<ElementText body={draft.body} spans={draft.spans}/>{:else}<WorkPresentation type={draft.type} work={draft.work}/>{/if}</div>
            {/if}
          {:else if element.type==='wb04.draw'}
            <DrawMark mark={element} rows={projected} select={taskDisabled || placing?undefined:()=>void navigate(element.id)}/>
          {:else}
            <button class="other-text" class:image-target={element.type==='wb06.image'} aria-label={'Edit '+elementCaption(element,rows.findIndex(row=>row.id===element.id))} disabled={saving || prompting || detached || taskPending} onclick={()=>navigate(element.id)}><ElementContent {element} rows={projected}/></button>
          {/if}
        </div>
      {/each}
      {#if placing && adding==='wb04.draw'}
        <MarkSurface bind:this={surface} style={markStyle} revision={detail?.focus.revision} origin={{x:extent.left,y:extent.top}}
          disabled={taskDisabled} complete={placeVisual}/>
      {:else if placing && placementRect && (adding!=='wb06.image' || imageSource)}
        <div class="placement-preview" style:width={placementRect.width+'px'} style:height={placementRect.height+'px'}
          style:left={placementRect.x-extent.left+'px'} style:top={placementRect.y-extent.top+'px'} aria-hidden="true">{#if adding==='wb06.image' && imageSource}<ImageCanvas image={newImage(imageSource.id)}/>{/if}</div>
      {/if}
    </div>
  </div>
  {#if draft?.type==='wb08.text'}
    {#if largerField}<div class="body-field">{@render bodyField()}</div>{/if}
  {:else if draft && 'work' in draft}
    {#key draft.elementId}<WorkFields bind:this={workFields} bind:draft initialItemId={draft?.elementId===initialElementId ? initialItemId : ''} disabled={!writable || prompting || overlay} {overlay}/>{/key}
  {/if}
  {#if prompting || review || needsRefresh || draft?.conflict || draft?.missing || detached || message || (dirty && !valid)}
    <div class="edit-status">
      {#if prompting}
        <strong>Leave with unsaved {kindName}?</strong>
        <button bind:this={keep} disabled={saving} onclick={()=>{answer(false);void focusBody()}}>Keep editing</button>
        <button disabled={saving} onclick={discard}>Discard</button>
        <button disabled={!canSave} onclick={()=>submit()}>Apply and continue</button>
      {:else if review}
        <strong>Delete {review.count} selected {review.count===1?'Element':'Elements'}?</strong>
        {#if review.count===rows.length}<span>The Focus will remain empty.</span>{/if}
        <button bind:this={cancelDeletion} onclick={()=>review=undefined}>Cancel</button>
        <button onclick={()=>{if(review)apply({action:'delete',ids:review.ids,confirmedCount:review.count},review.revision)}}>Confirm deletion</button>
      {:else if needsRefresh && !detached}
        <span role="alert">The current composition could not be confirmed.</span> <button disabled={taskPending} onclick={refreshDetail}>Reload composition</button>
      {:else if draft && (draft.missing || detached)}
        <p role="alert">This Element is no longer available for editing. Copy your draft before leaving.</p>
        <textarea data-role="recover-text" aria-label="Recoverable content" readonly value={draft?.type==='wb08.text' ? draft.body : JSON.stringify('visual' in draft?draft.visual:'structured' in draft?draft.structured:'chart' in draft?draft.chart:'patch' in draft?draft.patch:draft.work,null,2)}></textarea>
      {:else if draft?.conflict}
        <p role="alert">The saved {kindName} changed. Review it before choosing which version to keep.</p>
        {#if draft?.type==='wb08.text'}<pre><ElementText body={draft.conflict.body || '(empty)'} spans={draft.conflict.spans}/></pre>
        {:else if 'patch' in draft || 'chart' in draft}<pre>{JSON.stringify(draft.conflict.row,null,2)}</pre><label>Recoverable draft <textarea readonly value={JSON.stringify('patch' in draft?draft.patch:draft.chart,null,2)}></textarea></label>
        {:else if 'visual' in draft}<pre>{JSON.stringify(draft.conflict.visual,null,2)}</pre>
        {:else if 'structured' in draft}
          <StructuredPresentation type={draft.type} value={draft.conflict.structured}/>
          <label>Recoverable draft <textarea readonly value={JSON.stringify(draft.structured,null,2)}></textarea></label>
        {:else}<WorkPresentation type={draft.type} work={draft.conflict.work}/>{/if}
        {#if 'structured' in draft || 'patch' in draft}
          <button disabled={reviewEditor(draft,true)===draft} onclick={()=>{draft=reviewEditor(draft,true);message='Review retained fields before applying.';void focusBody()}}>Keep compatible edits</button>
        {:else}<button onclick={()=>{draft=reviewEditor(draft,true);message='Review your draft and save when ready.';void focusBody()}}>Keep my draft</button>{/if}
        <button onclick={()=>{if(!clearDraftRecord())return;draft=reviewEditor(draft,false);message='Saved content loaded.';void focusBody()}}>Use saved {kindName}</button>
      {:else}<p role="status">{detached?'This Focus is no longer available for editing.':issue || message}</p>{/if}
    </div>
  {/if}
</section>

<style>
  .draft-recovery{position:absolute;z-index:5;top:3.5rem;right:.5rem;max-width:min(28rem,90%);max-height:50%;overflow:auto;padding:.6rem;background:var(--paper);border:1px solid var(--line)}
  .draft-recovery pre{white-space:pre-wrap;overflow-wrap:anywhere}
  .focus-editor {position:absolute;inset:var(--bar-height) 0 0;z-index:2;display:grid;min-height:0;
    grid-template-columns:var(--rail-width) minmax(0,1fr);grid-template-rows:auto minmax(0,1fr) auto;background:var(--paper)}
  .focus-editor.fromExpanded {inset:0;z-index:7}
  .editor-bar {grid-column:1/-1;display:flex;gap:.75rem;align-items:center;border-bottom:1px solid var(--line);padding:.35rem .75rem}
  .editor-bar h2 {font:650 1.05rem/1.4 system-ui,sans-serif}.editor-bar span {margin-left:auto}
  .editor-rail {grid-row:2/4;display:grid;grid-template-rows:repeat(2,minmax(0,1fr));min-height:0;min-width:0;padding:0 .65rem;background:#e9ede4;border-right:1px solid var(--line)}
  .rail-panel {display:grid;grid-template-rows:auto minmax(0,1fr);min-height:0;min-width:0}
  .rail-scroll {overflow:auto;min-height:0;min-width:0}
  .element-list {max-height:clamp(4rem,16vh,10rem);overflow:auto}
  .placement-controls {min-width:0;margin:.5rem 0;padding:.4rem;border:1px solid var(--line)}
  .workbenches {display:flex;flex-wrap:wrap;gap:.25rem}.workbenches [aria-pressed=true] {outline:1px solid var(--accent)}
  .placement-controls label {display:block;margin:.25rem 0}.placement-controls input {width:5rem;max-width:100%}
  .placement-controls summary {cursor:pointer}
  h3 {font-size:1rem;margin:.4rem 0}.editor-rail button {display:block;padding:.2rem .4rem;text-align:left}
  .editor-rail [aria-current=true] {border-color:var(--accent)}
  .edit-port {min-height:0;min-width:0;overflow:auto;touch-action:none}
  .empty-composition {position:absolute;margin:1rem;color:inherit;pointer-events:none}
  .plane {position:relative;min-width:100%;min-height:100%}
  .edit-status {position:absolute;z-index:1;bottom:.5rem;left:calc(var(--rail-width) + .5rem);right:.5rem;max-height:55%;overflow:auto;
    background:var(--paper);border:1px solid var(--line);border-radius:.35rem;padding:.5rem}
  .edit-status p {margin:0}.edit-status pre {white-space:pre-wrap;overflow-wrap:anywhere;max-height:8rem;overflow:auto}
  .element-choice {display:flex;align-items:center;gap:.3rem}
  .element-box {position:absolute;box-sizing:border-box;border:1px solid var(--line);background:var(--paper)}
  .element-box.target {outline:1px solid var(--accent)}
  .text-preview,.other-text {display:block;width:100%;height:100%;box-sizing:border-box;padding:.5rem;overflow:auto;
    text-align:left;font:inherit;white-space:pre-wrap;overflow-wrap:anywhere;color:inherit;background:var(--paper);border:0}
  .in-box {display:grid;height:100%;grid-template-rows:minmax(0,1fr)}
  .in-box.formatted {grid-template-rows:repeat(2,minmax(0,1fr))}
  .in-box .text-preview {border-top:1px solid var(--line)}
  .text-input {width:100%;height:100%;box-sizing:border-box;resize:none;font:inherit;padding:.5rem;border:0;background:var(--paper);color:inherit}
  .element-box:focus-within {z-index:1}
  .roomy .plane {width:100%!important;height:100%!important}
  .roomy .element-box:not(.active),.roomy .grips {display:none}
  .roomy .element-box.active {inset:0!important;width:100%!important;height:100%!important;transform:none!important}
  .structured-box {height:100%;overflow:auto;padding:.8rem .35rem .35rem;box-sizing:border-box}
  .grips {z-index:1;position:absolute;inset:0;pointer-events:none;opacity:0}
  .target .grips,.element-box:hover .grips,.element-box:focus-within .grips {opacity:1}
  .grips button {position:absolute;pointer-events:auto;touch-action:none;padding:0 .35rem}
  .move {top:0;left:0;cursor:move}.resize {right:0;bottom:0;cursor:nwse-resize}.rotate {right:0;top:0;cursor:grab}
  .body-field {grid-column:2;display:flex;gap:.4rem;align-items:start;padding:.35rem .5rem;border-top:1px solid var(--line)}
  .body-field textarea {flex:1;min-width:0;height:clamp(3rem,12vh,8rem);font:inherit;resize:none}
  .placement-preview {position:absolute;box-sizing:border-box;border:2px dashed var(--accent);pointer-events:none}
  .placing,.placing * {cursor:crosshair}.placing .element-box,.placing .element-box * {pointer-events:none}
  .element-box.graphic {border:0;background:transparent;pointer-events:none}
  .graphic .image-target {pointer-events:auto;padding:0;white-space:normal;background:transparent}
  .graphic .grips {z-index:3}
  .placement-preview {overflow:hidden}
</style>
