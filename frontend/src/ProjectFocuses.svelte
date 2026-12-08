<script module lang="ts">
  import type {FocusAPIv1,FocusScope,FocusDetail} from './focus-contract'

  export async function readFocusSnapshot(api:Pick<FocusAPIv1,'composition'|'detail'>,owner:FocusScope,current:()=>boolean){
    const list=await api.composition(owner)
    const rows:FocusDetail[]=[]
    for(const record of list.entries){
      if(!current())return
      rows.push(await api.detail(owner,record.id))
    }
    if(current())return {list,rows}
  }
</script>

<script lang="ts">
  import {browserUUID} from './browser-uuid.ts'
  import {onDestroy, tick, untrack} from 'svelte'
  import {focusV1, readProjects, RequestError} from './api'
  import type {GenesisReceipt, FocusChange, FocusComposition, FocusRecord, LogicalRect, NativeKind} from './focus-contract'
  import {deletionText,focusCaption,focusLabel} from './focus-geometry'
  import NotificationControl from './NotificationControl.svelte'
  import type {WorkTarget} from './focus-contract'
  import ExpandedFocus from './ExpandedFocus.svelte'
  import {ExpandedSession} from './expanded-session.svelte'
  import FocusEditor from './FocusEditor.svelte'
  import type {VisualPlacement} from './visual-geometry'
  import {visualIssue} from './visual-draft'
  import type {ChartContent} from './calculation-contract'
  import {calculationLimit,calculationLimitMessage,newChart} from './calculation-draft'
  import {validSheetSize} from './sheet-grid'
  import FocusGenesis from './FocusGenesis.svelte'
  import {createFocusAttempt, type GenesisAttempt, validGenesis} from './focus-genesis'
  import {validTableSize} from './element-geometry'
  import type {ProjectDeparture} from './shell'

  import {genesisMatches,resumedFocusId,type PriorFocus,recoveryDescription,recoverGenesisAttempt,type GenesisInput,type GenesisRecord} from './project-drafts'
  import type {ProjectDraftSession} from './project-draft-session.svelte'
  import {workbenchNames} from './work-draft'
  let {recovery,resumeFocus,resolvedResume=$bindable(),loadedWorkspace=$bindable(''),initiated, target, authoring, scope, bindings, busy, expired, reload, position, menuOpen, dismissMenu, afterFirst, details = $bindable(), selected = $bindable(), overlay}: {
    resumeFocus?:PriorFocus
    resolvedResume?:PriorFocus
    loadedWorkspace?:string
    recovery?:ProjectDraftSession;initiated:boolean;target?:WorkTarget;authoring:boolean;scope: FocusScope; bindings:Record<string,string>; busy: boolean; expired: () => void; reload: () => Promise<boolean>
    menuOpen:boolean; dismissMenu:()=>void;afterFirst:(rect:LogicalRect|undefined)=>Promise<void>
    position: () => {x:number; y:number} | undefined; details: FocusDetail[]; selected: string; overlay: boolean
  } = $props()

  let expanded=$state<ExpandedSession>()
  let viewerNotice=$state('')
  $effect(()=>{
    if(viewerNotice){
      const timer=setTimeout(()=>{viewerNotice=''},5000)
      return ()=>clearTimeout(timer)
    }
  })
  let expandedView=$state<ExpandedFocus>()
  let expandOrigin:'actions'|'content'|'selector'='content'
  export function expandedOpen(){return !!expanded}
  let deferredReturn: (()=>boolean)|undefined
  export function resumeCollapsed(){return deferredReturn?.() ?? false}
  function retryExpanded(){
    const viewer=expanded,owner=scope
    if(viewer)void viewer.read(focusV1,owner,()=>viewer===expanded && sameScope(owner),expired)
  }
  export function expand(id:string,origin:'actions'|'content'|'selector'){
    if(expanded || editing || draft || renaming || confirmation || busy || saving || !composition)return
    const row=details.find(item=>item.focus.id===id && item.focus.workspaceId===scope.workspaceId)
    if(!row)return
    deferredReturn=undefined
    viewerNotice=''
    expandOrigin=origin
    dismissMenu()
    expanded=new ExpandedSession(row)
    retryExpanded()
  }
  async function collapse(){
    const viewer=expanded,origin=expandOrigin
    if(!viewer)return
    const {workspaceId,focusId,status}=viewer
    if(status==='gone')viewerNotice='The expanded Focus is no longer available.'
    expandedView?.stopPan()
    expanded=undefined
    await tick()
    function restore(){
      deferredReturn=undefined
      if(!live || expanded || workspaceId!==scope.workspaceId)return false
      const id=CSS.escape(focusId)
      const role=origin==='actions' ? '[data-focus-actions="'+id+'"]' : origin==='content' ? '[data-focus="'+id+'"]' : '[data-role="focus-menu"]'
      const control=status!=='gone' && document.querySelector<HTMLElement>(role+':not(:disabled)')
      const canvas=document.querySelector<HTMLElement>('[data-role="canvas"]')
      const target=control && control.getClientRects().length ? control : canvas ?? document.querySelector<HTMLElement>('[data-role="project-mode"]')
      target?.focus({preventScroll:true})
      return !!target
    }
    if(overlay)deferredReturn=restore
    else restore()
  }
  let handledTarget:WorkTarget|undefined
  let targetNotice=$state('')
  $effect(()=>{
    const next=target,owner=scope,list=composition,rows=details,waiting=loading
    if(!next){handledTarget=undefined;targetNotice='';return}
    if(handledTarget===next || next.projectId!==owner.projectId || next.workspaceId!==owner.workspaceId ||
      list?.workspaceId!==owner.workspaceId || waiting)return
    untrack(()=>{
      handledTarget=next
      const row=rows.find(d=>d.focus.id===next.focusId)
      if(!row){targetNotice='The referenced Focus is no longer available.';return}
      if(editorView?.hasDraft() || draft || operation){
        targetNotice='Finish the current edit before reopening the reference.';return
      }
      editorView?.stopPan();expandedView?.stopPan()
      editing=undefined;confirmation=undefined;renaming=undefined
      dismissMenu()
      selected=row.focus.id
      expanded=new ExpandedSession(row,next.elementId,next.itemId)
      expandOrigin='selector'
      targetNotice=''
      retryExpanded()
    })
  })
  function editExpanded(){
    if(!expanded || expanded.status!=='ready' || busy)return
    if(expanded.selectedElementId && !expanded.detail.elements.some(e=>e.id===expanded?.selectedElementId))return
    expandedView?.stopPan()
    editing={workspaceId:scope.workspaceId,initial:expanded.detail,elementId:expanded.selectedElementId,itemId:expanded.selectedItemId}
  }
  $effect(()=>{
    if(expanded?.status==='gone' && !editing)untrack(()=>{void collapse();void refresh(scope)})
  })
  let editing=$state<{workspaceId:string;initial:FocusDetail;elementId?:string;itemId?:string}>()
  let editorView=$state<FocusEditor>()
  export function editorOpen(){return !!editing}
  export function enterOverlay(){editorView?.interruptCompletion();stopEditorPan()}
  export function stopEditorPan(){editorView?.stopPan();expandedView?.stopPan()}
  export function editorOrigin(){editorView?.origin()}
  let composition = $state<FocusComposition>()
  let draft = $state<GenesisInput>()
  let base=$state<{scope:FocusScope; revision:number}>()
  let localRecord:GenesisRecord|undefined
  let retainedGenesis=$derived(recovery?.genesis.find(record=>record.generation===recovery?.owner.generation &&
    record.projectId===scope.projectId && record.workspaceId===scope.workspaceId))
  function captureGenesis(){
    if(!base || !draft || !recovery)return false
    const record:GenesisRecord={version:1,kind:'genesis',...recovery.owner,...base.scope,revision:base.revision,
      input:$state.snapshot(draft),...(attempt?{command:attempt.command}:{})}
    const saved=recovery.save(record)
    if(!saved || saved.kind!=='genesis')return false
    localRecord=saved
    return true
  }
  $effect(()=>{
    if(!draft || !base || !recovery || !dirty && !attempt)return
    // Track editable input here, keep storage reads outside the reactive dependencies.
    $state.snapshot(draft);attempt?.command
    untrack(captureGenesis)
  })
  async function checkCreation(record:GenesisRecord){
    const owner={...scope},session=recovery
    if(!record.command || record.projectId!==owner.projectId || record.workspaceId!==owner.workspaceId ||
      !session || record.generation!==session.owner.generation)return false
    try{
      const receipt=await focusV1.receipt(owner,record.command.requestId)
      if(receipt.requestId!==record.command.requestId || !sameScope(owner) || !await refresh(owner))return false
      if(receipt.firstInProject && !await reload())return false
      notice='Creation confirmed.'
      return session.discard(record)
    }catch(error){
      if(sameScope(owner))notice=error instanceof RequestError && error.status===404 ?
        'No creation receipt found. Keep the original request for retry, or explicitly discard it.' : describe(error)
      return false
    }
  }
  function reopenGenesis(record:GenesisRecord){
    if(!canManipulate() || !composition || !recovery || !genesisMatches(record,recovery.owner,scope))return
    if(record.revision!==composition.compositionRevision)return
    try{attempt=recoverGenesisAttempt(record)}catch{notice='The retained request could not be verified. Review and discard it.';return}
    rememberInvoker()
    dismissMenu()
    base={scope:{...scope},revision:record.revision}
    localRecord=record
    draft=structuredClone(record.input)
    notice=attempt?'Creation is unconfirmed. Check its receipt before retrying.':'Draft recovered. Review before creating.'
    detached=false
  }

  let confirmation = $state<{record:FocusRecord; stack:number; typed:string}>()
  let renaming = $state<{id:string; revision:number; value:string}>()
  let renameField = $state<HTMLInputElement>()
  let prompt = $state(false), saving = $state(false), loading = $state(false), detached = $state(false)
  let notice = $state(''), attempt = $state<GenesisAttempt>()
  let operation: Promise<boolean> | undefined
  let decision: Promise<boolean> | undefined, resolveDecision: ((allow:boolean)=>void) | undefined
  let selecting=$state(false)
  let generation = 0, live = true
  let invoker:HTMLElement|undefined
  let invokingFocus:string|undefined
  let opener=$state<HTMLButtonElement>()
  let field = $state<HTMLButtonElement>(), keep = $state<HTMLButtonElement>()
  let picker = $state<HTMLSelectElement>(), deleteField = $state<HTMLInputElement>()
  let current = $derived(composition?.entries.find(entry => entry.id === selected))
  let renameTarget=$derived(composition?.entries.find(entry=>entry.id===renaming?.id))
  let chartValid=$state(false)
  let genesisForm=$state<FocusGenesis>()
  let checkingImage=$state(false)
  let canCreate = $derived(!!draft && !checkingImage && !detached && !!composition && !loading &&
    draft.workspaceId === scope.workspaceId && !!draft.initialType && (draft.initialType!=='wb08.text' || validGenesis(draft.body)) &&
    (draft.initialType!=='wb02.chart' || chartValid) &&
    (draft.initialType!=='wb05.spreadsheet' || validSheetSize(draft.rowCount,draft.columnCount)) &&
    (draft.initialType!=='wb03.table' || validTableSize(draft.rowCount,draft.columnCount)) &&
    (draft.initialType!=='wb04.draw' || !!draft.placement && 'draw' in draft.placement && !visualIssue(draft.placement)) &&
    (draft.initialType!=='wb06.image' || !!draft.placement && 'image' in draft.placement && !visualIssue(draft.placement)))
  let dirty = $derived(!!draft && (!!draft.body || !!draft.initialType && draft.initialType!=='empty'))
  function sameScope(a: FocusScope) {
    return live && a.projectId === scope.projectId && a.environmentRevision === scope.environmentRevision &&
      a.workspaceId === scope.workspaceId && a.workspaceRevision === scope.workspaceRevision
  }
  function describe(error: unknown) {
    if(calculationLimit(error))return calculationLimitMessage
    if (error instanceof RequestError) {
      if (error.status === 401) { expired(); return 'Session closed.' }
      if (error.status === 409) return 'The Workspace changed. Review the current selection and try again.'
      if (error.status === 400) return 'Check the Focus name, text and placement.'
    }
    return 'Could not load the current Focus records. Retry when the Workspace is available.'
  }
  $effect(()=>{
    const prior=resumeFocus,list=composition
    if(!prior || prior===resolvedResume || !list || list.workspaceId!==scope.workspaceId ||
      prior.projectId!==scope.projectId || prior.workspaceId!==scope.workspaceId)return
    const id=resumedFocusId(prior,recovery?.owner,scope,list.entries)
    if(id)selected=id
    resolvedResume=prior
  })
  let notification=0
  export async function refreshCommitted(){
    const owner=scope, signal=++notification
    // A local Apply may publish a single Focus while the other tab changes a
    // different Focus. Read the whole composition after the local write settles.
    do{
      await finishWrites()
      if(signal!==notification || !sameScope(owner))return
      if(expanded)expanded.version++
      const read=generation+1
      if(await refresh(owner,signal) || read===generation)return
    }while(signal===notification && sameScope(owner))
  }
  async function refresh(owner=scope,signal=0) {
    const viewer=expanded,version=viewer?.version
    const read = ++generation
    const current=()=>read===generation && (!signal || signal===notification) && sameScope(owner)
    loading = true
    try {
      const snapshot=await readFocusSnapshot(focusV1,owner,current)
      if(!snapshot || !current())return false
      const {list,rows}=snapshot
      if(viewer && viewer===expanded && viewer.version===version){
        const row=rows.find(item=>item.focus.id===viewer.focusId)
        if(row)viewer.accept(row)
        else {viewer.version++;viewer.status='gone'}
      }
      details = rows
      composition = list
      if(renaming && !list.entries.some(entry=>entry.id===renaming?.id))renaming=undefined
      if (!list.entries.some(entry => entry.id === selected)) selected = list.entries.at(-1)?.id ?? ''
      loadedWorkspace=owner.workspaceId
      return true
    } catch (error) {
      if(current()){
        if(viewer && viewer===expanded && viewer.version===version && viewer.status!=='gone')viewer.status='unavailable'
        composition = undefined
        notice = describe(error)
      }
      return false
    } finally {
      if (read === generation && live) loading = false
    }
  }
  $effect(() => {
    const owner = scope
    untrack(() => {
      if (composition?.workspaceId !== owner.workspaceId) { loadedWorkspace=''; composition = undefined; details = []; selected = '' }
      if(expanded && expanded.workspaceId!==owner.workspaceId)expanded=undefined
      if(editing && editing.workspaceId!==owner.workspaceId && !editorView?.hasDraft())editing=undefined
      if (draft && draft.workspaceId !== owner.workspaceId) detached = true
      if (!details.some(row=>row.focus.id===renaming?.id)) renaming=undefined
      confirmation = undefined
      void refresh(owner)
    })
  })
  onDestroy(() => { live = false; generation++; resolveDecision?.(false) })
  function returnTo(control: HTMLElement | undefined) {
    void tick().then(() => {
      if(live && !overlay)(control?.isConnected && control.getClientRects().length ? control : returnControl())?.focus({preventScroll:true})
    })
  }
  export async function startCreation(origin:{x:number;y:number}|undefined=undefined) {
    if(!canManipulate() || !composition)return
    if(retainedGenesis){notice='Review or discard the retained Focus creation in the Focus menu.';return}
    base={scope:{...scope},revision:composition.compositionRevision}
    rememberInvoker()
    dismissMenu()
    chartValid=false
    draft = {workspaceId:scope.workspaceId, chart:newChart(), body:'', initialType:initiated?undefined:'empty', rowCount:2,columnCount:2,origin}
    notice = ''
    detached = false
    if(draft.initialType==='empty'){await submit();return}
    await tick()
    if (!overlay) field?.focus()
  }
  function rememberInvoker(control:HTMLElement|undefined=undefined){
    invoker=control ?? (document.activeElement instanceof HTMLElement ? document.activeElement : undefined)
    invokingFocus=invoker?.dataset.focusActions
  }
  function returnControl(){
    if(invoker?.isConnected && invoker.getClientRects().length)return invoker
    const restored=invokingFocus ? document.querySelector<HTMLElement>('[data-focus-actions="'+CSS.escape(invokingFocus)+'"]') : undefined
    if(restored?.getClientRects().length)return restored
    return document.querySelector<HTMLElement>('[data-role="focus-menu"]') ?? opener
  }
  function endDraft() {
    if(localRecord && !recovery?.discard(localRecord))return false
    localRecord=undefined
    base=undefined
    draft = undefined
    attempt = undefined
    detached = false
    return true
  }
  function answer(allow: boolean) {
    prompt = false
    resolveDecision?.(allow)
    resolveDecision = undefined
    decision = undefined
  }
  export async function prepareDeparture(target: ProjectDeparture|'park'): Promise<boolean> {
    if (selecting)return false
    if(target==='park'){
      if(editorView)return editorView.park()
      if(operation && !await operation || !live || renaming || confirmation || checkingImage)return false
      if(!draft)return true
      if(!recovery || !captureGenesis()){
        notice='Could not retain Focus creation. Keep this workspace open or copy your input.'
        return false
      }
      return true
    }
    if (editorView)return editorView.prepareDeparture()
    if (operation && !(await operation)) return false
    if (!live) return false
    if (!dirty && !attempt) { endDraft(); confirmation = undefined; renaming=undefined; return true }
    if (!decision) {
      decision = new Promise(resolve => { resolveDecision = resolve })
      prompt = true
      // A shell departure can also originate from another tab changing the
      // active Workspace. Inspect the scope while the draft stays mounted.
      if(target !== 'close-editor') void checkDraftOwner(scope)
      await tick()
      keep?.focus()
    }
    return decision ?? false
  }
  function keepEditing() { answer(false); returnTo(field) }
  async function discardDraft(): Promise<boolean> {
    const owner = scope
    if (attempt && !detached && base && sameScope(base.scope)) {
      // An uncertain response may already represent a committed creation.
      // Resolve it before releasing the draft or permitting a second attempt.
      try {
        const receipt=await focusV1.receipt(owner,attempt.command.requestId)
        if(!await reflectCreation(owner,receipt))return false
      } catch (error) {
        if (!(error instanceof RequestError && error.status === 404)) {
          notice = describe(error); return false
        }
        // A missing receipt can race an in-flight commit. Retain the key
        // until an explicit retry establishes the original outcome.
        notice = 'Creation is unconfirmed. Retry the frozen request to resolve it.'
        return false
      }
    }
    return endDraft()
  }
  async function discard() {
    if (saving) return
    const ok = await run(discardDraft)
    answer(ok)
    returnTo(ok ? returnControl() : field)
  }
  async function closeDraft() {
    if (await prepareDeparture('close-editor')) returnTo(returnControl())
  }
  async function recover() {
    try { notice = ''; await reconcileScope(scope) }
    catch(error) { if(live) notice=describe(error) }
  }
  async function checkDraftOwner(owner: FocusScope) {
    const reviewing=draft
    try {
      const latest=await readProjects()
      if(sameScope(owner) && draft===reviewing && draft) checkOwner(owner,latest)
    } catch(error) { if(sameScope(owner)) notice=describe(error) }
  }
  function checkOwner(owner: FocusScope, latest: Awaited<ReturnType<typeof readProjects>>) {
    if(latest.environment.revision===owner.environmentRevision && latest.environment.projectId===owner.projectId &&
        latest.workspaces?.selected===owner.workspaceId)return true
    detached=true
    composition=undefined
    notice='This Workspace is no longer active. Copy or discard your draft.'
    return false
  }
  async function reconcileScope(owner: FocusScope) {
    const latest = await readProjects()
    if (!sameScope(owner)) return
    if (!checkOwner(owner,latest)) return
    if (latest.workspaces?.revision !== owner.workspaceRevision) {
      await reload()
    } else await refresh(owner)
  }
  async function reflectCreation(owner:FocusScope,receipt:GenesisReceipt){
    if(!sameScope(owner) || !await refresh(owner))return false
    const record=composition?.entries.find(entry=>entry.id===receipt.focusId)
    if(record)selected=record.id
    if(receipt.firstInProject)await afterFirst(record?.rect)
    notice=record ? 'Focus created.' : 'The Focus was created and subsequently deleted.'
    return true
  }
  async function create() {
    if (!draft?.initialType || !canCreate || !composition) return false
    const owner = scope
    if(!base || !sameScope(base.scope)){notice='The creation scope changed. Review and discard this draft.';return false}
    if (!attempt) {
      const origin = draft.origin ?? position()
      if (!origin) { notice = 'Wait for the Workspace canvas to finish measuring.'; return false }
      if(base.revision!==composition.compositionRevision){
        base={scope:{...scope},revision:composition.compositionRevision}
        captureGenesis()
        notice='The composition changed. Review placement and choose Create again.'
        return false
      }
      attempt = createFocusAttempt(browserUUID(),base.revision,draft.body,origin,draft.initialType,draft.rowCount,draft.columnCount,draft.placement,draft.chart)
    }
    captureGenesis()
    const active = attempt
    try {
      const receipt = active.command.compositionRevision===composition.compositionRevision
        ? await active.submit(focusV1,owner,()=>sameScope(owner))
        : await focusV1.receipt(owner,active.command.requestId)
      if(receipt.requestId!==active.command.requestId)return false
      if(!await reflectCreation(owner,receipt))return false
      const createdTable=(active.command.initialType==='wb03.table' || active.command.initialType==='wb05.spreadsheet') && details.find(d=>d.focus.id===receipt.focusId &&
        d.elements.some(e=>e.id===receipt.elementId && e.type===active.command.initialType))
      if(!endDraft())return false
      if(createdTable && !resolveDecision)editing={workspaceId:owner.workspaceId,initial:createdTable,elementId:receipt.elementId}
      else returnTo(returnControl())
      return true
    } catch (error) {
      if (!sameScope(owner)) return false
      notice = describe(error)
      if (error instanceof RequestError && error.status === 409) {
        // The same frozen intent may be retried only after explicit review.
        if (active.rejected && error.message === 'stale_revision') attempt = undefined
        await reconcileScope(owner)
      } else if (error instanceof RequestError && error.status === 400 || active.rejected && calculationLimit(error)) attempt = undefined
      else if (!(error instanceof RequestError && error.status === 401))
        notice = 'Creation is unconfirmed. Retry to check its receipt.'
      return false
    }
  }
  function run(action: () => Promise<boolean>) {
    if (operation) return operation
    saving = true
    operation = action().catch(error => { if (live) notice = describe(error); return false })
      .finally(() => { operation = undefined; saving = false })
    return operation
  }
  async function submit() {
    const ok = await run(create)
    if (resolveDecision) { answer(ok); if (!ok) returnTo(field) }
  }
  export function finishWrites() { return editorView?.finishWrites() ?? operation ?? Promise.resolve(true) }
  function publish(saved:FocusDetail){
    if(saved.focus.workspaceId!==scope.workspaceId)return
    expanded?.accept(saved)
    const current=details.find(row=>row.focus.id===saved.focus.id)
    if(!current || current.focus.revision>saved.focus.revision)return
    ++generation
    loading=false
    details=details.map(row=>row.focus.id===saved.focus.id ? saved : row)
    if(composition)composition={...composition,entries:composition.entries.map(row=>row.id===saved.focus.id ? saved.focus : row)}
  }
  export function editSelected(control:HTMLElement|undefined=undefined,elementId=''){
    if(!canManipulate())return
    const initial=details.find(row=>row.focus.id===selected)
    if(!initial)return
    rememberInvoker(control)
    editing={workspaceId:scope.workspaceId,initial,elementId}
    notice=''
    dismissMenu()
  }
  function closeEditor(){
    editing=undefined
    if(expanded){
      if(expanded.status==='gone')return
      retryExpanded()
      void tick().then(()=>{
        if(!live || overlay)return
        const collapseButton=document.querySelector<HTMLElement>('[data-role="expanded-collapse"]')
        const edit=document.querySelector<HTMLElement>('[data-role="expanded-edit"]:not(:disabled)')
        const target=edit ?? collapseButton
        target?.focus({preventScroll:true})
      })
    }else returnTo(returnControl())
  }
  async function selectFromMenu(id:string){
    if(id===selected || selecting || editorView?.resolving())return
    selecting=true
    try{
      if(editorView){
        dismissMenu()
        if(!await editorView.prepareDeparture())return
      }
      if(!composition?.entries.some(row=>row.id===id))return
      const wasEditing=!!editing
      editing=undefined
      selected=id
      if(wasEditing)returnTo(document.querySelector<HTMLElement>('[data-role="focus-menu"]') ?? undefined)
    }finally{selecting=false}
  }
  export async function leaveMode(){
    if(renaming){return !operation || await operation}
    if(!await prepareDeparture('close-editor'))return false
    editing=undefined
    expanded=undefined
    return true
  }
  export function canManipulate() {
    return authoring && !!composition && !(busy || saving || loading || detached || draft || confirmation || renaming || editing || expanded)
  }
  async function changeRecord(command:FocusChange) {
    const owner=scope
    try {
      await focusV1.change(owner,command)
      if (!sameScope(owner)) return false
      notice=''
      return await refresh(owner)
    } catch(error) {
      if(sameScope(owner)) {
        notice=describe(error)
        if(error instanceof RequestError && error.status===409) await reconcileScope(owner)
        else await refresh(owner)
      }
      return false
    }
  }
  export function commitRectangle(record: FocusRecord, rect: LogicalRect) {
    if(!canManipulate() || record.workspaceId!==scope.workspaceId) return Promise.resolve(false)
    return run(()=>changeRecord({action:'rectangle',focusId:record.id,revision:record.revision,rect}))
  }
  export function layer(step:-1|1) {
    if(!current || !composition || !canManipulate())return
    const command:FocusChange={action:'layer',focusId:current.id,compositionRevision:composition.compositionRevision,step}
    void run(()=>changeRecord(command))
  }
  export async function openRename(control:HTMLElement|undefined=undefined) {
    if(!current || !canManipulate())return
    rememberInvoker(control)
    dismissMenu()
    renaming={id:current.id,revision:current.revision,value:current.name}
    await tick()
    renameField?.focus()
    renameField?.select()
  }
  async function submitRename() {
    const edit=renaming
    if(!edit || saving || busy)return
    const ok=await run(()=>changeRecord({action:'rename',focusId:edit.id,revision:edit.revision,name:edit.value}))
    if(ok) { renaming=undefined; returnTo(picker?.getClientRects().length ? picker : returnControl()) }
    else if(renaming===edit && renameTarget) edit.revision=renameTarget.revision
  }
  export async function reviewDelete(control:HTMLElement|undefined=undefined) {
    if (!current || !composition || !canManipulate()) return
    dismissMenu()
    confirmation = {record:current, stack:composition.compositionRevision, typed:''}
    notice = ''
    await tick()
    deleteField?.focus()
  }
  async function remove() {
    if (!confirmation || confirmation.typed !== deletionText(confirmation.record)) return false
    const owner = scope, {record, stack, typed} = confirmation
    try {
      await focusV1.change(owner,{action:'delete', focusId:record.id, revision:record.revision,
        compositionRevision:stack, elementCount:record.elementCount, confirmation:typed})
      if (!sameScope(owner)) return false
      confirmation = undefined
      if (!await refresh(owner)) return false
      notice = 'Focus deleted.'
      returnTo(selected ? picker : opener)
      return true
    } catch (error) {
      if (sameScope(owner)) {
        confirmation = undefined
        notice = describe(error)
        if (error instanceof RequestError && error.status === 409) await reconcileScope(owner)
        else await refresh(owner)
      }
      return false
    }
  }
  export function hasBackTarget(){return !!(editing || expanded || prompt || confirmation || renaming || draft)}
  export function escape(repeated: boolean) {
    if(editorView)return editorView.escape(repeated)
    if(expanded){
      if(!repeated && !expandedView?.stopPan())void collapse()
      return true
    }
    if(!authoring)return false
    if (repeated) return !!(saving || prompt || confirmation || renaming || draft)
    if (saving || genesisForm?.cancelGesture()) return true
    if (prompt) keepEditing()
    else if (confirmation) { confirmation = undefined; returnTo(picker?.getClientRects().length ? picker : returnControl()) }
    else if (renaming) { renaming=undefined; returnTo(picker?.getClientRects().length ? picker : returnControl()) }
    else if (draft) void closeDraft()
    else return false
    return true
  }
</script>

{#if targetNotice}<p class="notice" role="status">{targetNotice}</p>{/if}
{#if viewerNotice}<p class="notice" role="status">{viewerNotice}</p>{/if}
{#if expanded}
  {#key expanded}<ExpandedFocus bind:this={expandedView} detail={expanded.detail} bind:selectedElementId={expanded.selectedElementId} bind:selectedItemId={expanded.selectedItemId} status={expanded.status} covered={!!editing}
    {overlay} {busy} {bindings} {collapse} edit={editExpanded} retry={()=>retryExpanded()}/>{/key}
{/if}
{#if editing}
  <FocusEditor {recovery} bind:this={editorView} initial={editing.initial} initialElementId={editing.elementId} initialItemId={editing.itemId}
    detail={expanded ? (expanded.status==='gone' ? undefined : expanded.detail) : details.find(row=>row.focus.id===editing?.initial.focus.id)}
    fromExpanded={!!expanded} {scope} {bindings} {overlay} {busy} {publish} {reload} {expired} close={closeEditor}/>
{/if}
{#if authoring}
<div class="focus-tools" id="project-focus-controls" hidden={!menuOpen} role="group" aria-label="Workspace Focuses">
  {#if recovery?.notice}<p role="status">{recovery.notice}</p>{/if}
  {#if recovery?.unreadable}<button onclick={()=>recovery?.discardUnreadable()}>Discard unreadable drafts for this tab and profile</button>{/if}
  {#each recovery?.placements ?? [] as record}
    <details><summary>Draw placement · {record.generation===recovery?.owner.generation ? recoveryDescription(record) : 'Earlier profile generation'}</summary>
      {#if recovery?.owner.generation===record.generation}
        <pre>{JSON.stringify(record.submitted ?? {style:record.style,rect:record.rect},null,2)}</pre>
        {#if record.projectId===scope.projectId && record.workspaceId===scope.workspaceId && details.some(d=>d.focus.id===record.focusId)}
          <button disabled={!canManipulate()} onclick={event=>{selected=record.focusId;editSelected(event.currentTarget)}}>Review in editor</button>
        {/if}
      {/if}
      <button disabled={!!editing} onclick={()=>recovery?.discard(record)}>Discard Draw placement</button>
    </details>
  {/each}
  {#each recovery?.genesis ?? [] as record}
    <details><summary>Retained Focus creation · {record.generation===recovery?.owner.generation ? recoveryDescription(record) : 'Earlier profile generation'}</summary>
      {#if recovery && genesisMatches(record,recovery.owner,scope)}
        {#if record.revision===composition?.compositionRevision}
          <button disabled={!canManipulate()} onclick={()=>reopenGenesis(record)}>Recover creation</button>
        {:else}<p>The Workspace composition changed. Review the input before discarding it.</p>{/if}
      {:else}<p>Original scope unavailable here.</p>{/if}
      {#if recovery?.owner.generation===record.generation}
        <details><summary>Retained input</summary><pre>{JSON.stringify(record.input,null,2)}</pre></details>
      {/if}
      {#if record.command && record.projectId===scope.projectId && record.workspaceId===scope.workspaceId && record.generation===recovery?.owner.generation}
        <button disabled={!canManipulate()} onclick={()=>run(()=>checkCreation(record))}>Check creation receipt</button>
      {/if}
      {#if record.command}<p>Creation may already have committed. Discarding this local record leaves any created Focus in place.</p>{/if}
      <button disabled={!!draft || saving} onclick={()=>recovery?.discard(record)}>Discard retained creation</button>
    </details>
  {/each}
  {#if recovery?.records.length}
    <details><summary>Retained Workbench drafts ({recovery.records.length})</summary>
      {#each recovery.records as record}
        {@const here=record.projectId===scope.projectId && record.workspaceId===scope.workspaceId}
        {@const row=here && details.find(d=>d.focus.id===record.focusId)?.elements.find(e=>e.id===record.elementId && e.type===record.kind)}
        <p>{workbenchNames[record.kind]} · {record.generation===recovery?.owner.generation ? recoveryDescription(record) : 'Earlier profile generation'} · Element {record.elementId}</p>
        {#if record.generation!==recovery.owner.generation}<p>Profile generation changed.</p>
        {:else if row}
          <button disabled={!canManipulate()} onclick={event=>{selected=record.focusId;editSelected(event.currentTarget,record.elementId)}}>Review in editor</button>
        {:else if here && composition && !loading}<p>Target unavailable.</p>
        {:else}<p>Open the original Workspace to review this draft.</p>{/if}
        {#if record.generation===recovery.owner.generation}
          <details><summary>Retained input</summary><pre>{JSON.stringify(record.edits,null,2)}</pre></details>
        {/if}
        <button disabled={!!editing} onclick={()=>recovery?.discard(record)}>Discard retained draft</button>
      {/each}
    </details>
  {/if}
  <button bind:this={opener} data-role="genesis" disabled={!canManipulate()}
    onclick={()=>startCreation()}>+ Focus</button>
  {#if composition?.entries.length}
    <label>Focus <select bind:this={picker} data-role="focus-selector" value={selected} onchange={event=>{const id=event.currentTarget.value;event.currentTarget.value=selected;void selectFromMenu(id)}} disabled={!canManipulate() && (!editing || busy || saving)}>
      {#each composition.entries as record (record.id)}<option value={record.id} aria-label={focusLabel(record)} title={focusLabel(record)}>{focusCaption(record,composition.entries)}</option>{/each}
    </select></label>
    <button disabled={!canManipulate() || !current} onclick={()=>expand(selected,'selector')}>Expand Focus</button>
    <button disabled={!canManipulate() || !current} onclick={()=>editSelected()}>Edit Focus</button>
    <button disabled={!canManipulate() || !current} onclick={()=>openRename()}>Rename Focus…</button>
    <button disabled={!canManipulate() || !current || composition.entries.at(-1)?.id===selected} onclick={()=>layer(1)}>Bring forward</button>
    <button disabled={!canManipulate() || !current || composition.entries[0]?.id===selected} onclick={()=>layer(-1)}>Send backward</button>
    <button disabled={!canManipulate() || !current} onclick={()=>reviewDelete()}>Delete Focus…</button>
    {#if menuOpen && current}<NotificationControl {scope} focusId={current.id} {expired}/>{/if}
  {/if}
  {#if !composition && !loading && !detached}<button onclick={recover}>Reload Focuses</button>{/if}
</div>
{#if draft && (draft.initialType!=='empty' || !saving || prompt)}
  <section class="sheet" aria-label="Create Focus">
    {#if !composition && !loading && !detached}<button onclick={recover}>Reload Workspace</button>{/if}
    {#if recovery?.notice}<p role="status">{recovery.notice}</p>{:else if !recovery && dirty}<p role="status">Draft recovery is unavailable. Keep this tab open.</p>{/if}
    <FocusGenesis bind:drawStyle={draft.drawStyle} bind:chartControls={draft.chartControls} bind:this={genesisForm} {overlay} bind:checking={checkingImage} bind:placement={draft.placement} bind:body={draft.body} bind:chart={draft.chart} validity={value=>chartValid=value} bind:initialType={draft.initialType} bind:rowCount={draft.rowCount} bind:columnCount={draft.columnCount}
      bind:textChoice={field} bind:keepButton={keep} frozen={!!attempt} {detached} {busy} {saving}
      {prompt} {notice} {canCreate} {submit} {keepEditing} {discard} {closeDraft}/>
  </section>
{:else if renaming}
  <form class="sheet" onsubmit={event=>{event.preventDefault();void submitRename()}}>
    {#if renameTarget}<h2>Rename {focusLabel(renameTarget)}</h2>{/if}
    <label>Focus name <input bind:this={renameField} bind:value={renaming.value} readonly={saving}/></label>
    <button disabled={busy || saving || !renameTarget}>Save name</button>
    <button type="button" disabled={saving} onclick={()=>{renaming=undefined;returnTo(picker?.getClientRects().length ? picker : returnControl())}}>Cancel</button>
    <p role="status">{notice}</p>
  </form>
{:else if confirmation}
  <form class="sheet" onsubmit={event => {event.preventDefault(); void run(remove)}}>
    <h2>Delete {focusLabel(confirmation.record)}?</h2>
    <p>This removes the Focus and its {confirmation.record.elementCount} owned {confirmation.record.elementCount === 1 ? 'Element' : 'Elements'}.</p>
    <label>Type the {confirmation.record.name ? 'Focus name' : 'full Focus ID'} to confirm <input bind:this={deleteField} bind:value={confirmation.typed} /></label>
    <button disabled={saving || busy || confirmation.typed !== deletionText(confirmation.record)}>Confirm deletion</button>
    <button type="button" disabled={saving} onclick={() => { confirmation = undefined; returnTo(picker?.getClientRects().length ? picker : returnControl()) }}>Cancel</button>
  </form>
{:else if notice}<p class="notice" role="status">{notice}</p>{/if}
{:else if notice && !composition && !loading}
  <div class="notice recovery"><button onclick={recover}>Reload Focuses</button></div>
{/if}

<style>
  .focus-tools[hidden] {display:none}
  .focus-tools {position:absolute;z-index:4;top:var(--bar-height);left:clamp(.5rem,18vw,14rem);
    max-width:min(22rem,90%);padding:.65rem;border:1px solid var(--line);border-radius:.4rem;background:var(--paper);display:flex;flex-wrap:wrap;align-items:center;gap:.5rem;justify-content:center}
  select {max-width:min(16rem,55vw)}
  .notice {position:absolute;bottom:.5rem;left:calc(var(--rail-width) + 1rem);background:var(--paper);border-radius:.3rem;padding:0 .45rem;pointer-events:none}
  .recovery {pointer-events:auto}
  h2 {overflow-wrap:anywhere}
  .sheet {position:absolute;z-index:2;inset:var(--bar-height) clamp(.5rem,8vw,8rem) auto;max-height:85%;overflow:auto;
    padding:.75rem 1rem;background:var(--paper);border:1px solid var(--line);border-radius:.5rem}
  h2,p {margin:.3rem 0}
  label {display:inline-flex;align-items:center;gap:.5rem}
  button {margin:.15rem}
</style>
