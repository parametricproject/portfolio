<script lang="ts">
  import {onDestroy,onMount,tick,setContext,untrack} from 'svelte'
  import {captureCaret,restoreProjectFocus} from './focus-text'
  import {ProjectMode} from './project-mode.svelte'
  import ProjectFocuses from './ProjectFocuses.svelte'
  import NotificationControl from './NotificationControl.svelte'
  import {SheetClipboard} from './sheet-clipboard'
  import {calculationContext} from './calculation-context'
  import {ImagePreviews,imageContext} from './image-previews'
  import ElementContent from './ElementContent.svelte'
  import {elementCaption} from './work-draft'
  import type {FocusDetail,LogicalRect,WorkTarget} from './focus-contract'
  import type {ProjectDeparture} from './shell'
  import WorkspaceInkTools from './WorkspaceInkTools.svelte'
  import {InkSession} from './workspace-ink-session.svelte'
  import type {InkTool} from './workspace-ink'
  import {newDraw} from './visual-geometry'
  import WorkspaceCanvas from './WorkspaceCanvas.svelte'
  import type {Environment} from './api'
  import {SourceCatalog,sourceContext} from './project-sources.svelte'
  import type {Profile,Project,WorkspaceCommand,WorkspaceSet} from './api'
  import {boundKey,isTextEntry,keyAction} from './navigation'
  import {handleProjectBack} from './project-keys'
  import {handleProjectReturnKey} from './shell'
  import {validOwner,type PriorFocus,type DraftOwner,type ProjectStorageFactory} from './project-drafts'
  import {ProjectDraftSession} from './project-draft-session.svelte'
  let {draftOwner,draftStorage,resumeFocus,onPriorWork,onLeaveWorkspace,target,profile,project,busy,message,bindings,workspaces,update,reload,environment,expired}:{
    onLeaveWorkspace?:()=>Promise<void>
    onPriorWork?:(work:{projectId:string;projectName:string;workspaceId:string;workspaceName:string;focusId:string;focusName:string})=>void
    resumeFocus?:PriorFocus
    draftOwner?:DraftOwner;draftStorage?:ProjectStorageFactory;target?:WorkTarget;profile:Profile;project:Project;busy:boolean;message:string;bindings:Record<string,string>
    workspaces?:WorkspaceSet;update:(revision:number,command:WorkspaceCommand)=>Promise<boolean>;reload:()=>Promise<boolean>;environment:Environment;expired:()=>void
  }=$props()
  let draftKey=$derived(validOwner(draftOwner,profile.id)
    ? JSON.stringify([draftOwner.contextId,draftOwner.profileId,draftOwner.generation]) : '')
  // Updating navigation props must preserve the draft session and its keyed Focus view.
  let storageFactory=$derived(draftStorage)
  let recovery=$derived.by(()=>{
    if(typeof window==='undefined' || !draftKey)return
    const [contextId,profileId,generation]=JSON.parse(draftKey) as [string,string,string]
    const storage=storageFactory
    return untrack(()=>new ProjectDraftSession({contextId,profileId,generation},storage,record=>{
      if(project.id!==record.projectId || selected?.id!==record.workspaceId)return
      const focus=record.kind==='genesis' ? undefined : details.find(row=>row.focus.id===record.focusId)
      return {profileName:profile.name,projectName:project.name,workspaceName:selected.name,focusName:focus?.focus.name}
    }))
  })
  let draftCount=$derived(recovery ? recovery.records.length+recovery.genesis.length+recovery.placements.length : 0)
  let calculationEpoch=$state(0)
  const previews=new ImagePreviews(undefined,undefined,undefined,()=>draftKey)
  $effect.pre(()=>{previews.syncOwner()})
  setContext(imageContext,previews)
  onDestroy(()=>previews.dispose())
  const catalog=new SourceCatalog(()=>expired(),undefined,undefined,()=>profile.id)
  setContext(sourceContext,catalog)
  function refreshSources(){calculationEpoch++;void catalog.refresh()}
  function compositionChanged(){
    calculationEpoch++
    void focuses?.refreshCommitted()
  }
  function recheckFiles(){previews.clear();refreshSources()}
  // Chooser return can refocus the window while its chosen file is being checked.
  function refocus(){previews.evictUnused();refreshSources()}
  let sourceWorkspace=$derived(workspaces?.selected)
  $effect(()=>{
    sourceWorkspace
    untrack(refreshSources)
  })
  onMount(()=>{
    window.addEventListener('portfolio-composition-changed',compositionChanged)
    window.addEventListener('portfolio-sources-changed',recheckFiles)
    window.addEventListener('focus',refocus)
    return ()=>{
      catalog.clear()
      window.removeEventListener('portfolio-composition-changed',compositionChanged)
      window.removeEventListener('portfolio-sources-changed',recheckFiles)
      window.removeEventListener('focus',refocus)
    }
  })
  const mode=new ProjectMode()
  let authoring=$derived(mode.current==='build')
  let leaving=$state(false)
  let modeControl:HTMLSelectElement
  let live=true
  onDestroy(()=>{live=false})
  async function switchMode(next:string){
    if(busy || leaving)return
    const owner=environment.revision,workspace=workspaces?.selected
    const changed=await mode.change(next,async()=>{
      canvas?.cancelPan()
      focuses?.stopEditorPan()
      dismissMenus()
      if(ink && !await ink.finish())return false
      if(focuses && !await focuses.leaveMode())return false
      return live && owner===environment.revision && workspace===workspaces?.selected
    })
    if(changed){
      inkTool='navigate'
      if(editor?.action==='delete')editor=null
      await tick()
      if(!live)return
      canvas?.fitMode()
      if(!overlay)modeControl.focus({preventScroll:true})
    }
  }
  let canvas=$state<WorkspaceCanvas>()
  let focuses=$state<ProjectFocuses>()
  let editingFocus=$derived(focuses?.editorOpen() ?? false)
  let expandedFocus=$derived(focuses?.expandedOpen() ?? false)
  let covered=$derived(editingFocus || expandedFocus)
  let details=$state<FocusDetail[]>([]), selectedFocus=$state('')
  let overlay=$state(false)
  const menus=['Project','Workspace','Focus','View'] as const
  let menu=$state<typeof menus[number]>()
  let bar=$state<HTMLElement>()
  let context=$state<{id:string;left:number;top:number;control:HTMLButtonElement}>()
  let contextPanel=$state<HTMLElement>()
  let activeDetail=$derived(details.find(row=>row.focus.id===selectedFocus))
  let layerIndex=$derived(details.findIndex(row=>row.focus.id===selectedFocus))
  let initiated=$derived(project.initiated===true)
  function dismissMenus(){menu=undefined;context=undefined}
  async function toggleMenu(choice:typeof menus[number]){
    canvas?.cancelPan()
    context=undefined
    menu=menu===choice ? undefined : choice
    if(menu){
      await tick()
      if(menu===choice)area.querySelector<HTMLElement>('#project-'+choice.toLowerCase()+'-controls:not([hidden]) :is(button,select,input):enabled')?.focus({preventScroll:true})
    }
  }
  function outside(event:PointerEvent){
    if(!(event.target instanceof Element) || !area?.contains(event.target))return
    if(!event.target.closest('.workbench-bar,.dropdown,.focus-tools,.tools,.context-actions,[data-focus-actions]'))dismissMenus()
  }
  async function cardActions(id:string,control:HTMLButtonElement){
    if(canvas?.manipulating() || !focuses?.canManipulate())return
    selectedFocus=id
    if(context?.id===id){dismissMenus();return}
    menu=undefined
    const button=control.getBoundingClientRect(), bounds=area.getBoundingClientRect()
    context={id,control,left:button.left-bounds.left,top:button.bottom-bounds.top}
    await tick()
    if(context?.id===id && contextPanel){
      context.left=Math.max(0,Math.min(context.left,area.clientWidth-contextPanel.offsetWidth))
      context.top=Math.max(0,Math.min(context.top,area.clientHeight-contextPanel.offsetHeight))
      contextPanel.querySelector<HTMLButtonElement>('button:enabled')?.focus()
    }
  }
  function openExpansion(id:string,origin:'content'|'actions'){
    if(mode.pending || leaving || editor || busy)return
    canvas?.cancelPan()
    focuses?.expand(id,origin)
  }
  function restoreMenu(){
    const target=context?.control ?? area?.querySelector<HTMLButtonElement>('[data-menu="'+menu+'"]')
    dismissMenus()
    target?.focus({preventScroll:true})
  }
  function layer(step:-1|1){
    const control=context?.control
    dismissMenus()
    focuses?.layer(step)
    if(control)void focuses?.finishWrites().then(()=>{if(!overlay && control.isConnected)control.focus({preventScroll:true})})
  }
  async function afterFirst(rect:LogicalRect|undefined){
    if(rect){
      if(!canvas)throw new Error('Wait for the active Workspace canvas')
      canvas.revealRectangle(rect)
      await canvas.flush()
    }
    if(!await reload())throw new Error('Could not refresh Project after Focus creation')
  }
  let sameWorkspaceCommand=false
  let scope=$derived(workspaces && {projectId:project.id,workspaceId:workspaces.selected,
    environmentRevision:environment.revision,workspaceRevision:workspaces.revision})
  setContext(calculationContext,{clipboard:new SheetClipboard(),profileId:()=>profile.id,scope:()=>scope,generation:(id:string)=>[profile.id,calculationEpoch,details.find(d=>d.focus.id===id)],expired:()=>expired()})
  let inkTool=$state<InkTool>('navigate'),inkRadius=$state(12)
  let brushes=$state({freehand:newDraw('freehand'),line:newDraw('line'),arrow:newDraw('arrow'),rectangle:newDraw('rectangle'),ellipse:newDraw('ellipse')})
  const inkKey=$derived(scope && JSON.stringify([profile.id,scope.projectId,scope.environmentRevision,scope.workspaceId,scope.workspaceRevision]))
  const ink=$derived(inkKey ? untrack(()=>new InkSession({...scope!},expired)) : undefined)
  $effect(()=>{
    const owner=ink
    if(owner){untrack(()=>{void owner.refresh()});return ()=>owner.dispose()}
  })
  let caret:ReturnType<typeof captureCaret>,lastField:ReturnType<typeof captureCaret>
  function rememberField(event:FocusEvent){
    const field=event.target
    if(field instanceof HTMLTextAreaElement || field instanceof HTMLInputElement){
      const range=captureCaret(field)
      if(range?.role)lastField=range
    }
  }
  let focusVisit=0
  export function enterOverlay(){
    focusVisit++
    if(overlay)return
    const field=previous instanceof HTMLTextAreaElement || previous instanceof HTMLInputElement ? previous : undefined
    caret=captureCaret(field) ?? (editingFocus ? lastField : undefined)
    overlay=true
    focuses?.enterOverlay()
    canvas?.cancelPan()
  }
  export async function prepareDeparture(target:ProjectDeparture|'park'){
    if(mode.pending || leaving)return false
    focusVisit++
    if(target==='park' && editor)return false
    if(target!=='park')focuses?.stopEditorPan()
    overlay=false
    canvas?.cancelPan()
    leaving=true
    const keepWorkspace=target==='workspace' && sameWorkspaceCommand
    try{
      if(ink && !await ink.finish())return false
      if(keepWorkspace)return await (focuses?.finishWrites() ?? true)
      return await (focuses?.prepareDeparture(target) ?? true)
    }finally{leaving=false}
  }
  let generation=$state(0)
  export async function flushViewport(){await canvas?.flush()}
  async function reloadCanvas(){if(await reload())generation++}
  let back:HTMLButtonElement
  let selector=$state<HTMLElement>()
  let area:HTMLElement
  let field=$state<HTMLInputElement>()
  let previous:HTMLElement|undefined
  let selected=$derived(workspaces?.entries.find(w=>w.id===workspaces.selected))
  let loadedWorkspace=$state('')
  let resolvedResume=$state.raw<PriorFocus>()
  $effect(()=>{
    if(resumeFocus && resolvedResume!==resumeFocus)return
    if(!selected || selected.id!==loadedWorkspace || !draftOwner || !onPriorWork)return
    const focus=activeDetail?.focus
    const work={projectId:project.id,projectName:project.name,workspaceId:selected.id,workspaceName:selected.name,
      focusId:focus?.workspaceId===selected.id ? focus.id : '',focusName:focus?.workspaceId===selected.id ? focus.name : ''}
    untrack(()=>onPriorWork?.(work))
  })
  let index=$derived(workspaces?.entries.findIndex(w=>w.id===workspaces.selected) ?? -1)
  let editor=$state<{action:'create'|'rename'|'delete';id:string;revision:number;name:string}|null>(null)
  let inkEnabled=$derived(!busy && !overlay && !leaving && !mode.pending && !editor && !focuses?.hasBackTarget())
  let value=$state('')
  let previousWorkspace:string|undefined
  let priorRole:string|undefined, priorFocus:string|undefined
  export async function focusEnvironment(){
    const visit=++focusVisit,owner=profile.id,projectId=project.id,workspaceId=workspaces?.selected,environmentRevision=environment.revision
    const returning=overlay,range=previousWorkspace===workspaceId ? caret : undefined
    if(returning)refreshSources()
    overlay=false
    const updated=returning && editingFocus ? Promise.resolve(focuses?.finishWrites()).then(tick) : tick()
    await restoreProjectFocus(updated,()=>live && !overlay && !leaving && focusVisit===visit && profile.id===owner &&
      project.id===projectId && workspaces?.selected===workspaceId && environment.revision===environmentRevision,()=>{
      if(focuses?.resumeCollapsed())return []
      const same=previousWorkspace===workspaceId
      const role=(value:string|undefined)=>value && area?.querySelector<HTMLElement>('[data-role="'+CSS.escape(value)+'"]')
      return [
        same && previous?.dataset.role===priorRole && previous?.dataset.focus===priorFocus && previous,
        same && role(priorRole),
        same && priorFocus && area?.querySelector<HTMLElement>('[data-focus="'+CSS.escape(priorFocus)+'"]'),
        editingFocus && same && role(range?.role),
        editingFocus && area?.querySelector<HTMLElement>('[data-role="recover-text"],textarea[data-role^="edit-text-"],input[data-role^="work-title-"],input[data-role^="column-title-"],input[data-role^="cell-"],select[data-role^="cell-"],button[data-role^="table-options-"]'),
        editingFocus && role('editor-port'),
        expandedFocus && !editingFocus && role('expanded-collapse'),
        previous && role('focus-menu'),role('canvas'),modeControl,back
      ]
    },range)
    if(focusVisit===visit)caret=undefined
  }
  onMount(()=>{void focusEnvironment()})
  function remember(event:FocusEvent){if(event.target instanceof HTMLElement){
    focusVisit++
    overlay=false
    caret=undefined
    previous=event.target
    previousWorkspace=workspaces?.selected
    priorRole=previous.dataset.role
    priorFocus=previous.dataset.focus
  }}
  let canBack=$derived(!busy && !leaving && !mode.pending && !!(menu || context || editor || canvas?.manipulating() || focuses?.hasBackTarget()))
  function cancelActive(){
    if(canvas?.cancelFocus())return true
    if(menu || context){restoreMenu();return true}
    if(editor){void cancel();return true}
    return focuses?.escape(false) ?? false
  }
  function shortcut(event:KeyboardEvent){
    const button=event.target
    if(!(button instanceof HTMLElement) || !(area?.contains(button) || button===back))return
    const textEntry=isTextEntry(button) && !(button instanceof HTMLInputElement && button.type==='range')
    const pickerToggle=button.closest('[data-entity-search]')?.querySelector<HTMLButtonElement>('[data-search-toggle]')
    if(handleProjectBack(event,bindings,textEntry,overlay,()=>{
      if(!pickerToggle)return cancelActive()
      pickerToggle.click()
      pickerToggle.focus({preventScroll:true})
      return true
    }))return
    if(event.defaultPrevented || event.isComposing || overlay)return
    if(button.closest('.strip') && workspaces){
      const key=boundKey(event.key,bindings)
      const action=keyAction(event,false,false,false,key)
      if(action==='move' && (key==='ArrowLeft' || key==='ArrowRight')){
        event.preventDefault()
        const focused=workspaces.entries.findIndex(w=>w.id===button.dataset.workspace)
        const next=workspaces.entries[focused+(key==='ArrowLeft'?-1:1)]
        if(next && !busy)void send(workspaces.revision,{action:'select',id:next.id})
        return
      }
    }
    if(button instanceof HTMLButtonElement)handleProjectReturnKey(event,bindings,()=>button.click())
  }
  async function open(action:'create'|'rename'|'delete'){
    if(!selected || !workspaces || (initiated && action!=='rename'))return
    dismissMenus()
    editor={action,id:selected.id,name:selected.name,revision:workspaces.revision}
    value=action==='rename'?selected.name:''
    await tick()
    field?.focus()
    field?.select()
  }
  async function focusSelection(){
    await tick()
    if(menu==='Workspace')selector?.querySelector<HTMLElement>('[aria-current="true"]')?.focus()
    else bar?.querySelector<HTMLButtonElement>('[data-menu="Workspace"]')?.focus()
  }
  async function cancel(){editor=null;await focusSelection()}
  async function send(revision:number,cmd:WorkspaceCommand){
    if(initiated && cmd.action!=='rename')return
    sameWorkspaceCommand=cmd.action==='move' || cmd.action==='rename'
    let pending
    try { pending=update(revision,cmd) } finally { sameWorkspaceCommand=false }
    if(await pending)await cancel()
  }
  function submit(event:SubmitEvent){
    event.preventDefault()
    if(!editor || editor.revision!==workspaces?.revision)return
    const {action,id,revision}=editor
    if(action==='delete')void send(revision,{action,id,confirmation:value})
    else if(action==='rename')void send(revision,{action,id,name:value})
    else void send(revision,{action,name:value})
  }
</script>

<svelte:window onkeydown={shortcut} onpointerdowncapture={outside}/>
<header class="project-header">
  <button bind:this={back} aria-disabled={!canBack} onclick={()=>{if(canBack && !overlay)cancelActive()}} onfocus={remember}
    data-role="project-back" aria-label="Back">‹</button>
  <h1>{project.name}</h1>
  <select aria-label="Project mode" data-role="project-mode" bind:this={modeControl} value={mode.current}
    aria-disabled={busy || mode.pending || leaving} onfocus={remember}
    onchange={event=>{const next=event.currentTarget.value;event.currentTarget.value=mode.current;void switchMode(next)}}>
    <option value="build">Build</option><option value="view">View</option>
  </select>
</header>
<section bind:this={area} class="project-canvas" class:viewing={!authoring} aria-label="Project environment" onfocusin={remember} onfocusout={rememberField}>
  {#if authoring}
    <nav class="workbench-bar" inert={expandedFocus} aria-label="Project controls" bind:this={bar}>
      {#each menus as choice}
        <button type="button" data-menu={choice} data-role={choice==='Focus'?'focus-menu':undefined}
          aria-expanded={menu===choice} aria-controls={'project-'+choice.toLowerCase()+'-controls'} onclick={()=>toggleMenu(choice)}>{choice}{#if choice==='Focus' && draftCount} · Drafts ({draftCount}){/if} <span aria-hidden="true">▾</span></button>
      {/each}
    </nav>
    <div class="dropdown project-dropdown" id="project-project-controls" hidden={menu!=='Project'}>
      <span>{profile.name}</span>
      {#if onLeaveWorkspace}<button disabled={busy || leaving} onclick={onLeaveWorkspace}>Leave workspace</button>{/if}
      {#if scope && menu==='Project'}<NotificationControl {scope} {expired}/>{/if}
    </div>
  {/if}
  {#if selected && workspaces && scope}
    {#if authoring}
      <nav class="dropdown workspace-dropdown" hidden={menu!=='Workspace'} id="project-workspace-controls" aria-label="Workspaces" bind:this={selector}>
        <div class="strip">
          {#each (initiated ? [selected] : workspaces.entries) as w (w.id)}
            <button data-workspace={w.id} aria-current={w.id===selected.id?'true':undefined} disabled={busy}
              onclick={()=>workspaces && w.id!==workspaces.selected && send(workspaces.revision,{action:'select',id:w.id})}>{w.name}</button>
          {/each}
        </div>
        {#if !initiated}<button disabled={busy} aria-label="Create Workspace" onclick={()=>open('create')}>New Workspace</button>{/if}

        <div class="actions" role="group" aria-label="Selected Workspace actions">
          <button disabled={busy} onclick={()=>open('rename')}>Rename</button>
          {#if !initiated}<button disabled={busy || index===0} onclick={()=>workspaces && selected && send(workspaces.revision,{action:'move',id:selected.id,step:-1})}>Move left</button>
          <button disabled={busy || index===workspaces.entries.length-1} onclick={()=>workspaces && selected && send(workspaces.revision,{action:'move',id:selected.id,step:1})}>Move right</button>
          <button disabled={busy || workspaces.entries.length===1} onclick={()=>open('delete')}>Delete Workspace…</button>{/if}
        </div>
      </nav>
      {#if editor}
        <form class="workspace-editor" data-workspace-editor onsubmit={submit}>
          <label>{editor.action==='delete'?'Type the Workspace name to confirm deletion':editor.action==='create'?'New Workspace name':'Workspace name'}
            <input bind:this={field} required bind:value />
          </label>
          <button disabled={busy || editor.revision!==workspaces.revision || (editor.action==='delete'?value!==editor.name:!value.trim())}>{editor.action==='delete'?'Confirm deletion':'Save'}</button>
          <button type="button" onclick={cancel}>Cancel</button>
        </form>
      {/if}
      {#if editingFocus && menu==='View'}
        <div class="dropdown editor-view" id="project-view-controls"><button onclick={()=>{focuses?.editorOrigin();dismissMenus()}}>Return to composition origin</button></div>
      {/if}
    {/if}
    {#key recovery}<ProjectFocuses {recovery} {resumeFocus} bind:resolvedResume bind:loadedWorkspace {initiated} {target} {authoring} bind:this={focuses} {bindings} {scope} menuOpen={menu==='Focus'} dismissMenu={dismissMenus} {afterFirst} {busy} {expired} {reload} {overlay}
      bind:details bind:selected={selectedFocus} position={()=>initiated ? {x:0,y:0} : canvas?.focusPlacement()}/>{/key}
    {#if authoring}
      <aside class="task-rail" inert={covered} class:concealed={covered} aria-label="Workspace tools">
        <h2>Tasks</h2>
        <button disabled={!focuses?.canManipulate()} onclick={()=>focuses?.startCreation()}>New Focus</button>
        {#if activeDetail}
          {#each ['Move','Resize'] as task}
            <button class="spatial-task" disabled={!focuses?.canManipulate() || !!editor}
              title={'Drag to '+task.toLowerCase()+' the selected Focus'}
              onpointerdown={event=>canvas?.beginTask(event,task==='Move'?'move':'se')}
              onclick={event=>{if(event.detail===0)canvas?.locateHandle(task==='Move'?'move':'se')}}>{task}</button>
          {/each}
          <button disabled={!focuses?.canManipulate() || layerIndex===details.length-1} onclick={()=>layer(1)}>Bring forward</button>
          <button disabled={!focuses?.canManipulate() || layerIndex===0} onclick={()=>layer(-1)}>Send backward</button>
          <button disabled={!focuses?.canManipulate()} onclick={()=>focuses?.reviewDelete()}>Delete Focus…</button>
        {/if}
        {#if ink}<WorkspaceInkTools session={ink} disabled={!inkEnabled} bind:tool={inkTool} bind:brushes bind:radius={inkRadius}/>{/if}
        <h2>Elements</h2>
        {#each activeDetail?.elements ?? [] as element,i (element.id)}
          {#if ['wb03.table','wb04.draw','wb06.image','wb02.chart','wb05.spreadsheet'].includes(element.type)}
            <button disabled={!focuses?.canManipulate()} onclick={e=>focuses?.editSelected(e.currentTarget,element.id)}>{elementCaption(element,i)}</button>
          {:else}<details><summary>{elementCaption(element,i)}</summary><div class="rail-content"><ElementContent {element}/></div></details>{/if}
        {/each}
      </aside>
    {/if}
    {#key selected.id+':'+workspaces.revision+':'+generation}
      <WorkspaceCanvas {ink} {inkTool} {inkEnabled} {inkRadius} inkBrush={brushes[inkTool==='navigate'||inkTool==='erase'?'freehand':inkTool]} {authoring} bind:this={canvas} name={selected.name} viewport={workspaces.viewport} {bindings} {busy} {expired}
        {environment} workspaceId={selected.id} workspaceRevision={workspaces.revision} reload={reloadCanvas} viewMenu={menu==='View' && !covered} concealed={covered} expand={id=>openExpansion(id,'content')}
        actionsFor={context?.id} openActions={cardActions} dismissActions={dismissMenus} suggest={point=>focuses?.startCreation(point)}
        focusLocked={!focuses?.canManipulate() || !!editor || mode.pending} commitRectangle={(record,rect)=>focuses?.commitRectangle(record,rect) ?? Promise.resolve(false)}
        details={details.filter(row=>row.focus.workspaceId===selected?.id)} {selectedFocus} selectFocus={id=>selectedFocus=id}/>
    {/key}
    {#if authoring && context && context.id===selectedFocus && activeDetail}
      <div class="context-actions" id="focus-card-actions" bind:this={contextPanel} role="dialog" aria-label="Focus actions"
        style:left={context.left+'px'} style:top={context.top+'px'}>
        <button disabled={!focuses?.canManipulate()} onclick={()=>openExpansion(selectedFocus,'actions')}>Expand Focus</button>
        <button disabled={!focuses?.canManipulate()} onclick={()=>focuses?.openRename(context?.control)}>Rename…</button>
        <button disabled={!focuses?.canManipulate() || layerIndex===details.length-1} onclick={()=>layer(1)}>Bring forward</button>
        <button disabled={!focuses?.canManipulate() || layerIndex===0} onclick={()=>layer(-1)}>Send backward</button>
        <button disabled={!focuses?.canManipulate()} onclick={()=>focuses?.reviewDelete(context?.control)}>Delete Focus…</button>
        <button disabled={!focuses?.canManipulate()} onclick={()=>focuses?.editSelected(context?.control)}>Edit Focus</button>
      </div>
    {/if}
  {:else}
    <button disabled={busy} onclick={reload}>Reload Workspaces</button>
  {/if}
  {#if message}<p class="status" role="status">{message}</p>{/if}
</section>

<style>
  :global(#app:has(.project-canvas)) {height:100svh}
  .project-header {display:grid;grid-template-columns:1fr minmax(0,2fr) 1fr}
  .project-header button {justify-self:start}
  .project-header select {justify-self:end;align-self:center}
  .project-header h1 {text-align:center;overflow-wrap:anywhere;font:650 clamp(1.25rem,2.4vw,1.9rem)/1.2 system-ui,sans-serif}
  .project-header {background:#e9ede4;padding:.65rem 1rem}
  .project-dropdown span {display:block;margin-bottom:.35rem}
  .project-canvas {--rail-width:clamp(7rem,17vw,12rem);--bar-height:3rem;position:relative;flex:1;min-height:0;display:grid;
    grid-template-columns:var(--rail-width) minmax(0,1fr);grid-template-rows:var(--bar-height) minmax(0,1fr)}
  .project-canvas.viewing {grid-template-columns:minmax(0,1fr);grid-template-rows:minmax(0,1fr)}
  .workbench-bar {grid-column:1/-1;display:flex;align-items:center;gap:.5rem;padding:0 .75rem;border-bottom:1px solid var(--line);background:var(--paper)}
  .workbench-bar button {padding:.2rem .7rem;min-width:5.5rem}
  .workbench-bar [aria-expanded=true] {border-color:var(--accent);color:var(--accent)}
  .workbench-bar span {font-size:.7em}
  .concealed {visibility:hidden}
  .editor-view {left:clamp(.5rem,29vw,20rem)}
  .task-rail {grid-column:1;grid-row:2;overflow:auto;min-height:0;border-right:1px solid var(--line);padding:.65rem;background:#e9ede4}
  .task-rail button {display:block;background:transparent;border:0;text-align:left;padding:.2rem}
  .spatial-task {touch-action:none;cursor:grab}
  .task-rail h2 {font:650 1.05rem/1.5 system-ui,sans-serif}
  .task-rail h2:not(:first-child){margin-top:.8rem;padding-top:.6rem;border-top:1px solid var(--line)}
  .rail-content {white-space:pre-wrap;overflow-wrap:anywhere}
  .dropdown,.workspace-editor,.context-actions {position:absolute;top:var(--bar-height);z-index:5;background:var(--paper);padding:.6rem;
    border:1px solid var(--line);border-radius:.35rem;box-shadow:0 4px 12px #24363125;max-width:96%;max-height:75%;overflow:auto}
  .dropdown[hidden] {display:none}
  .project-dropdown {left:.75rem}
  .workspace-dropdown,.workspace-editor {left:min(6.75rem,12vw)}
  .context-actions {display:grid;min-width:9rem;gap:.2rem}
  .context-actions button {text-align:left;padding:.2rem .55rem}
  .context-actions button:disabled {background:transparent;color:#69756d;border-style:dashed;cursor:default}
  .status {position:absolute;bottom:.5rem;right:.75rem;background:var(--paper);padding:.25rem .6rem}
  .strip,.actions,form {display:flex;align-items:center;gap:.4rem;flex-wrap:wrap}
  .strip {max-height:9rem;overflow:auto}
  .strip [aria-current="true"] {background:var(--accent);color:white}
  .actions {margin-top:.45rem}
</style>
