<script lang="ts">
  import { onMount, tick, untrack } from 'svelte'
  import MenuRail from './MenuRail.svelte'
  import PreferencesPanel from './PreferencesPanel.svelte'
  import PrimarySettings from './PrimarySettings.svelte'
  import ApplicationInformation from './ApplicationInformation.svelte'
  import RetainedNativeDrafts from './RetainedNativeDrafts.svelte'
  import PrimarySessions from './PrimarySessions.svelte'
  import {NativeDraftEditor} from './native-draft-editor.svelte'
  import NativeDraftControls from './NativeDraftControls.svelte'
  import ProfileManager from './ProfileManager.svelte'
  import ReminderPanel from './ReminderPanel.svelte'
  import {reminderIndex} from './reminders'
  import {readMilestones,RequestError,type Reminder} from './api'
  import type {MilestoneProjection,WorkTarget} from './focus-contract'
  import {milestoneForEntry,skillReturn,withMilestoneLabels} from './skill-milestones'
  import type {MenuRequest} from './shell'
  import ProjectCreation from './ProjectCreation.svelte'
  import ProjectContext from './ProjectContext.svelte'
  import {projectColumn} from './project-column'
  import CreationControl from './CreationControl.svelte'
  import LegacyNotesMigration from './LegacyNotesMigration.svelte'
  import NotesContent from './NotesContent.svelte'
  import DirectoryPanel from './DirectoryPanel.svelte'
  import ContextLinksButton from './ContextLinksButton.svelte'
  import {directoryIndex, experienceIndex, restore, type Cursor} from './directories'
  import {writeDirectory,type Trees,type DirectoryChange,type Profile,type Settings,type Project,type ProjectSnapshot} from './api'
  import { categories, root, view, activationTarget, choose, open, back, move, navigationLabels, boundKey, keyAction, isTextEntry, type Selection } from './navigation'
  let {profile,settings,trees,reminders,expired,projectCatalog,selectedProject,launchProject,onWorkTarget,menuRequest,save,signOut,stop,change,switchTo,busy,message,primary=false,choosePrimaryProfile,ownerSessionEnded,leaveWorkspace}: {
    reminders:Reminder[];expired:()=>void;projectCatalog:ProjectSnapshot;selectedProject:string;launchProject:(project:Project)=>Promise<void>;onWorkTarget?:(target:WorkTarget)=>Promise<boolean>;menuRequest?:MenuRequest|null;profile:Profile;settings:Settings;trees:Trees;stop:()=>Promise<void>
    change:(job:()=>Promise<unknown>,success:string,onError?:(error:unknown)=>boolean)=>Promise<void>;switchTo:(id:string)=>Promise<void>
    save:(s:string)=>Promise<void>;signOut:()=>Promise<void>;busy:boolean;message:string
    primary?:boolean;choosePrimaryProfile?:()=>Promise<void>;ownerSessionEnded?:(all:boolean)=>Promise<void>;leaveWorkspace?:()=>Promise<void>}=$props()
  function menuDestination(request:MenuRequest):Selection|undefined {
    if(request.target==='projects'){
      const destination=root(categories.findIndex(category=>category.label==='Projects'))
      const path=selectedProject ? projectIndex.path(selectedProject) : []
      if(path.length)return {...destination,path}
      const folderPath=request.folderId && projectIndex.folderById.has(request.folderId) ? projectIndex.path(request.folderId) : []
      return folderPath.length ? {...destination,path:[...folderPath,0]} : destination
    }
    if(request.target==='reminders'){
      const destination=root(categories.findIndex(category=>category.label==='Reminders'))
      const path=request.entryId ? indexes.reminders.path(request.entryId) : []
      return path.length ? {...destination,path} : destination
    }
    if(request.target==='skills')return root(categories.findIndex(category=>category.label==='Skills'))
    if(request.target==='settings'){
      const destination=root(categories.findIndex(category=>category.label==='Settings'))
      return choose(destination,categories[destination.category].entries.findIndex(entry=>entry.label==='Overlay'))
    }
  }
  let cursor:Cursor|null=$state(null)
  let allNotes=$derived(directoryIndex(trees.notes))
  let projectIndex=$derived(projectColumn(projectCatalog))
  let milestones=$state<MilestoneProjection[]|null>(null)
  let milestoneStatus=$state<'loading'|'unavailable'|'ready'>('loading')
  let milestoneRead=0
  let workPending=$state(false)
  let indexes=$derived({projects:projectIndex,skills:experienceIndex(withMilestoneLabels(trees.skills,milestones),'skills'),interests:experienceIndex(trees.interests,'interests'),notes:experienceIndex(trees.notes,'notes'),reminders:reminderIndex(reminders)})
  function scopeOf(name:string){
    switch(name){case 'Projects':return 'projects';case 'Notes':return 'notes';case 'Skills':return 'skills';case 'Interests':return 'interests';case 'Reminders':return 'reminders';default:return null}
  }
  let catalog=$derived(categories.map(c=>{
    const scope=scopeOf(c.label)
    if(scope)return {...c,entries:indexes[scope].roots}
    if(primary && c.label==='Settings')return {...c,entries:[...c.entries,
      {label:'Authentication'},{label:'Connectivity'},{label:'Diagnostics'}]}
    return c
  }))
  let position:Selection=$state(untrack(()=>menuRequest ? menuDestination(menuRequest) ?? root(0) : root(0)))
  let category=$derived(catalog[position.category].label)
  let scope=$derived(scopeOf(category))
  let tree=$derived(scope==='reminders' || scope==='projects'?null:scope)
  let selection=$derived(scope && cursor ? {category:position.category,path:restore(cursor,indexes[scope])} : position)
  let current=$derived(view(selection,catalog))
  let project=$derived(scope==='projects' ? projectIndex.projects.get(current.selected?.id ?? '') : undefined)
  let projectFolder=$derived(scope==='projects' ? projectIndex.folderById.get(current.selected?.id ?? '') : undefined)
  let milestone=$derived(scope==='skills' ? milestoneForEntry(indexes.skills.nodes.get(current.selected?.id ?? '')?.record,milestones) : undefined)
  let option = $derived(current.selected?.label)
  let nested = $derived(current.parents.length > 0)
  let pendingExit = $state<'logout'|'shutdown'|null>(null)
  let keys = $derived(settings.preferences.bindings)
  let editorPanel=$state<{cancelEditing:()=>boolean}>()
  let panel: HTMLElement
  let menu: HTMLElement
  let nameField = $state<HTMLInputElement>()
  let name = $state('')
  let editing = $state(false)
  const profileDraft=new NativeDraftEditor()
  $effect(()=>{
    const input={name}
    if(editing && profileDraft.ready && !profileDraft.candidate)untrack(()=>profileDraft.capture(input))
  })
  let previous: HTMLElement | null = null

  export function canRestore(){
    return !busy && !editing && !pendingExit &&
      !menu?.querySelector('form:not([data-recovery-passive]),[data-recovery-draft],[data-cancel-editor]')
  }

  let idle=$state(false)
  const labels=navigationLabels(value=>idle=value)
  onMount(() => {
    if(!menuRequest)skillReturn.clear()
    menu.focus()
    labels.activity()
    return ()=>{labels.dispose();milestoneRead++;profileDraft.detach()}
  })
  $effect(()=>{
    const request=menuRequest
    if(!request)return
    untrack(()=>{
      const saved=request.target==='skills' ? skillReturn.take(profile.id) : undefined
      if(saved){
        select({category:categories.findIndex(category=>category.label==='Skills'),path:restore(saved,indexes.skills)})
        return
      }
      const destination=menuDestination(request)
      if(destination)select(destination)
      else restoreMenu()
    })
  })
  $effect(()=>{
    if(scope==='skills'){
      // A refreshed tree can add or remove references without changing selection.
      trees.skills.revision
      untrack(()=>void refreshMilestones())
    }
  })
  async function refreshMilestones(){
    if(scope!=='skills')return
    const version=++milestoneRead
    try{
      const rows=await readMilestones()
      if(version===milestoneRead){milestones=rows;milestoneStatus='ready'}
    }catch(err){
      if(version!==milestoneRead)return
      if(err instanceof RequestError && err.status===401)expired()
      milestones=null
      milestoneStatus='unavailable'
    }
  }
  async function openMilestone(){
    if(!milestone || !onWorkTarget || busy || workPending)return
    const saved={id:current.selected?.id ?? '',parents:current.parents.map(parent=>parent.id!),row:current.index}
    skillReturn.remember(profile.id,saved)
    workPending=true
    try{
      if(!await onWorkTarget(milestone))skillReturn.clear()
    }catch{
      skillReturn.clear()
    }finally{workPending=false}
  }
  function select(next: Selection) {
    labels.activity()
    if(next.category!==selection.category || next.path.join()!==selection.path.join())panel.scrollTop=0
    pendingExit=null
    const target=view(next,catalog)
    const name=catalog[next.category].label
    cursor=scopeOf(name) ? {
      id:target.selected?.id ?? '',parents:target.parents.map(p=>p.id!),row:target.index
    } : null
    position=next
    if(editing)profileDraft.detach()
    editing = false
    menu.focus({preventScroll:true})
  }
  async function mutate(input:DirectoryChange):Promise<boolean> {
    const scope=tree
    if (!scope || busy) return false
    const startingPosition=position
    const revision=trees[scope].revision
    let id=''
    await change(async()=>{id=(await writeDirectory(scope,revision,input)).id},'Directory updated.')
    await tick()
    if(id && tree===scope && position===startingPosition && trees[scope].revision>revision){
      const note=scope==='notes'?allNotes.nodes.get(id)?.record:undefined
      const path=indexes[scope].path(note?.kind==='text'?note.parent:id)
      select(path.length ? {category:position.category,path} : selection)
    }
    return Boolean(id)
  }
  async function fileLegacyNote(input:DirectoryChange) {
    const origin=document.activeElement
    await change(()=>writeDirectory('notes',trees.notes.revision,input),'Earlier note filed.')
    await tick()
    if(origin && !origin.isConnected && document.activeElement===document.body && menu?.isConnected)menu.focus({preventScroll:true})
  }
  function restoreMenu() {
    labels.activity()
    void refreshMilestones()
    if (previous?.isConnected && menu.contains(previous)) previous.focus({preventScroll:true})
    if (!menu.contains(document.activeElement)) menu.focus({preventScroll:true})
  }
  function rememberFocus(event:FocusEvent) {
    if (!(event.target instanceof HTMLElement)) return
    const creator=event.target.closest('[data-create-entry]')
    previous=creator?.querySelector<HTMLButtonElement>(':scope > button') ?? event.target
  }
  function activate() {
    labels.activity()
    const target = activationTarget(selection,catalog)
    if (target === 'directory') select(open(selection,catalog))
    else if (milestone && onWorkTarget) void openMilestone()
    else if (project) {if(!busy)void launchProject(project)}
    else if (target === 'rename') void edit()
    else {
      const control=panel.querySelector<HTMLElement>('input:not(:disabled),select:not(:disabled),button:not(:disabled),summary')
      const target=control ?? menu.querySelector<HTMLElement>('.column-create button')
      target?.focus()
    }
  }
  function clickOption(index: number) {
    if (index !== current.index) select(choose(selection, index,catalog))
    else activate()
  }
  async function edit() {
    name=profile.name;editing=true
    void profileDraft.begin('profile-name',profile.id,profile.revision,{name})
    await tick();nameField?.focus();nameField?.select()
  }
  function cancelProfileName(){
    if(!busy && profileDraft.clearWritten()){
      profileDraft.detach();editing=false;menu.focus()
    }
  }
  async function submit(event:SubmitEvent) {
    event.preventDefault()
    if(busy || profileDraft.checking || profileDraft.candidate)return
    const submitted=profileDraft.submitting({name})
    await save(name)
    if (profile.name===name.trim()) {
      if(submitted)profileDraft.clearWritten(submitted)
      profileDraft.detach();editing=false;menu.focus()
    }
  }
  function navigate(event:KeyboardEvent) {
    if (!(event.target instanceof Node) || (!menu.contains(event.target) && event.target!==document.body)) return
    const key=boundKey(event.key,keys)
    // The persistent shell owns the Overlay binding in both environments.
    if (key==='/') return
    const creator=event.target instanceof HTMLElement ? event.target.closest('[data-create-entry]') : null
    const action=keyAction(event,isTextEntry(event.target),false,event.target===menu,key,Boolean(creator))
    if (!action) return
    event.preventDefault()
    if (action==='back' || action==='cancelEdit'){
      const cancel=event.target instanceof HTMLElement ? event.target.closest('form')?.querySelector<HTMLButtonElement>('[data-cancel-editor]') : null
      if(cancel){cancel.click();return}
      if(editorPanel?.cancelEditing())return
    }
    switch (action) {
      case 'cancelCreation': creator?.querySelector<HTMLButtonElement>('[data-cancel-editor]')?.click(); break
      case 'moveCreation': {
        const choices=Array.from(creator?.querySelectorAll<HTMLButtonElement>('.creation-actions button') ?? [])
        const current=choices.findIndex(button=>button===event.target)
        const next=key==='ArrowDown'?current+1:current-1
        choices[Math.max(0,Math.min(next,choices.length-1))]?.focus()
        break
      }
      case 'move': select(move(selection,key,catalog)); break
      case 'activate': activate(); break
      case 'cancelEdit': cancelProfileName(); break
      case 'back': select(back(selection)); break
      case 'control': if(event.target instanceof HTMLButtonElement) event.target.click(); break
    }
  }
</script>

<svelte:window onkeydown={navigate} onfocus={refreshMilestones}/>
<header><span class="brand">Portfolio</span><h1>System Menu</h1><span>{profile.name}</span></header>
<section class="workspace" aria-label="System Menu navigation" tabindex="-1" bind:this={menu} onfocusin={rememberFocus}>
  <MenuRail axis="categories" activity={labels.activity} label="Categories" items={catalog} index={selection.category}
    pick={(i)=>select(root(i))}/>
  <div class="context">
    {#if nested}
      <button class="parent" aria-label={'Back to selection: '+current.parents.at(-1)?.label} onclick={()=>select(back(selection))}>‹ {current.parents.at(-1)?.label}</button>
    {/if}
    <div class="experience-column">
    {#key current.parents.at(-1)?.id ?? current.parents.at(-1)?.label ?? category}
      <MenuRail axis="options" activity={labels.activity} label={category+' options'} items={current.entries} index={current.index} {idle} pick={clickOption}/>
    {/key}
    {#if tree}
      {#key JSON.stringify([tree,current.parents.at(-1)?.id])}
        <CreationControl {tree} revision={trees[tree].revision} milestones={tree==='skills'?milestones ?? undefined:undefined} parent={current.parents.at(-1)?.id ?? ''} {busy} apply={mutate}/>
      {/key}
    {:else if scope==='projects'}
      {#key current.parents.at(-1)?.id ?? ''}
        <ProjectCreation parent={current.parents.at(-1)?.id ?? ''} parentRevision={projectIndex.folderById.get(current.parents.at(-1)?.id ?? '')?.revision ?? 0} {busy} {change}
          selectFolder={id=>{const path=projectIndex.path(id);if(scope==='projects' && path.length)select({category:position.category,path})}}/>
      {/key}
    {/if}
    </div>
    <article class:skills-context={tree==='skills'} bind:this={panel} aria-labelledby="context-title" aria-live="polite" aria-atomic="false">
      {#if nested}<small>{[category,...current.parents.map(parent=>parent.label)].join(' › ')}</small>{/if}
      <h2 id="context-title">{option ?? ((tree==='notes' || tree==='skills') && nested ? current.parents.at(-1)?.label : nested?(scope==='reminders'?'No reminders':'Empty directory'):category)}</h2>
      {#if tree==='notes'}
        {@const folder=current.selected?.id ?? current.parents.at(-1)?.id ?? ''}
        {#key folder}
          <NotesContent index={allNotes} revision={trees.notes.revision} {folder} {busy} {expired} backBinding={keys.Escape} apply={mutate} leave={()=>menu.focus({preventScroll:true})}/>
        {/key}
      {/if}
      {#if tree}
        {#key JSON.stringify([tree,current.parents.at(-1)?.id,current.selected?.id])}
          <DirectoryPanel bind:this={editorPanel} index={indexes[tree]} revision={trees[tree].revision} treeLabel={category} parent={current.parents.at(-1)?.id ?? ''}
            selected={current.selected?.id ?? ''} {milestone} {milestoneStatus} openMilestone={onWorkTarget ? openMilestone : undefined}
            inspect={tree==='skills' ? row=>select(choose(open(selection,catalog),row,catalog)) : undefined} {busy} apply={mutate} enter={()=>select(open(selection,catalog))} leave={()=>menu.focus()}/>
        {/key}
        {#if (tree==='skills' || tree==='interests') && current.selected?.id}
          {#key tree+':'+current.selected.id}
            <ContextLinksButton context={tree} ownerId={current.selected.id} {busy} {expired} backBinding={keys.Escape}/>
          {/key}
        {/if}
      {:else if scope==='reminders'}
        {#key JSON.stringify([current.parents.at(-1)?.id,current.selected?.id,reminders.find(r=>r.id===current.selected?.id)?.revision])}
          <ReminderPanel bind:this={editorPanel} record={reminders.find(r=>r.id===current.selected?.id)} group={current.parents.at(-1)?.label ?? current.selected?.label ?? 'Upcoming'} {change} {busy} {expired} backBinding={keys.Escape} enter={nested?undefined:()=>select(open(selection,catalog))} leave={()=>menu.focus()}/>
        {/key}
      {:else if category==='Profile' && option==='Display name'}
        {#if editing}
          <form onsubmit={submit}>
            <label for="name">Profile display name</label><input id="name" bind:this={nameField} bind:value={name} required/>
            <NativeDraftControls draft={profileDraft} revision={profile.revision} {busy} apply={input=>{if(typeof input.name==='string')name=input.name}}/>
            <button class="primary" disabled={busy || profileDraft.checking || !!profileDraft.candidate}>Save</button>
            <button type="button" onclick={cancelProfileName}>Cancel</button>
          </form>
        {:else}
          <p>{profile.name}</p><button onclick={edit}>Rename profile</button>
        {/if}
      {:else if category==='Profile' && option==='Manage profiles'}
        {#if primary}
          <p>Active profile: {profile.name}</p>
          <button disabled={busy} onclick={choosePrimaryProfile}>Choose a profile…</button>
        {/if}
        <ProfileManager profiles={settings.profiles} active={profile.id} {change} {switchTo} {busy} {primary}/>
      {:else if category==='Profile'}
        <p>{primary?'Primary Instance owner session':'Local browser session'}</p>
        {#if pendingExit}
          <p>{pendingExit==='logout' ? primary?'Sign out here? Other tabs using this browser session will also sign out.':'Close this session and return to the launch screen?' : 'Shut down Portfolio and disconnect this browser?'}</p>
          <button onclick={()=>pendingExit=null}>Cancel</button>
          <button disabled={busy} onclick={pendingExit==='logout' ? signOut : stop}>{pendingExit==='logout' ? primary?'Confirm sign out':'Confirm close session' : 'Confirm shutdown'}</button>
        {:else}
          {#if primary && leaveWorkspace}
            <p>Leave this workspace to resume it later while staying signed in.</p>
            <button disabled={busy} onclick={leaveWorkspace}>Leave workspace</button>
          {/if}
          <button disabled={busy} onclick={()=>pendingExit='logout'}>{primary?'Sign out here…':'Close session…'}</button>
          {#if !primary}<button disabled={busy} onclick={()=>pendingExit='shutdown'}>Shut down Portfolio…</button>{/if}
        {/if}
        {#if primary && ownerSessionEnded && !pendingExit}
          <PrimarySessions {busy} {expired} sessionEnded={ownerSessionEnded}/>
        {/if}
      {:else if category==='Settings' && option==='Storage'}
        <p>Active profile: {profile.name}</p><code>{profile.id}</code>
        <p>Profile database: {settings.databaseBytes.toLocaleString()} bytes (SQLite pages)</p>
        <LegacyNotesMigration index={allNotes} {busy} apply={fileLegacyNote}/>
      {:else if category==='Settings' && option==='Application information'}
        <ApplicationInformation/>
      {:else if category==='Settings' && option==='Retained drafts'}
        <RetainedNativeDrafts/>
      {:else if category==='Settings' && primary && ownerSessionEnded && option && ['Authentication','Connectivity','Diagnostics'].includes(option)}
        {#key option}
          <PrimarySettings section={option} {busy} {expired} sessionEnded={ownerSessionEnded}/>
        {/key}
      {:else if category==='Settings'}
        {#key settings.preferences.revision}
          <PreferencesPanel {settings} option={option ?? ''} {busy} {change}/>
        {/key}
      {:else if scope==='projects'}
        {#key JSON.stringify([current.selected?.id,project?.revision ?? projectFolder?.revision])}
          <ProjectContext bind:this={editorPanel} {project} folder={projectFolder} folders={projectIndex.folderById}
            emptyFolder={!current.selected?.children?.length} {busy} {change} launch={launchProject}
            enter={()=>select(open(selection,catalog))} leave={()=>menu.focus({preventScroll:true})}/>
        {/key}
      {:else}
        <p>{category} tools are scheduled for a later milestone.</p>
      {/if}
      <div role="status">{message}</div>
    </article>
  </div>
</section>
