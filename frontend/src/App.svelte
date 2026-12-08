<script lang="ts">
  import { onMount, tick, untrack, type Component } from 'svelte'
  import ProjectEnvironment from './ProjectEnvironment.svelte'
  import {ProjectDepartureGate} from './shell'
  import type {MenuRequest,ShellOverlayProps,ProjectInteractionsV1,ProjectDeparture} from './shell'
  import {readMilestones,readAlerts,navigateWork,type WorkTarget,writeWorkspace,type WorkspaceCommand,readProjects,launchProject,returnFromProject,type Project,type ProjectSnapshot} from './api'
  import SystemMenu from './SystemMenu.svelte'
  import ApplicationInformation from './ApplicationInformation.svelte'
  import PrimaryAccess from './PrimaryAccess.svelte'
  import {BrowserContextBusy,hasPrimaryOwnerSession,isPrimary,isPrimarySessionStorageEvent,ownerLogin,parkPrimaryContext,preparePrimaryTab,primaryChanges,primaryProfiles,readOwnerStatus,refreshPrimaryIdentity,resumeInactiveContext,selectPrimaryContext,setupOwner,writePreviousLocation,type OwnerStatus,type PreviousWork,type WorkLocation} from './primary-client'
  import {pollPrimaryChanges} from './primary-poll'
  import {createPersistentDraftStorage} from './persistent-drafts'
  import {browserLockExpirySeconds} from './browser-lock'
  import { readClientContext, type ClientContext, hasSession, logout, readProfile, readSettings, readDirectory, readReminders,type Reminder, type Trees, renameProfile, switchProfile, shutDown, RequestError, unlock, type Profile, type Settings } from './api'

  let {persistentOverlay:Overlay,ownerStatus}:{persistentOverlay?:Component<ShellOverlayProps>;ownerStatus?:OwnerStatus|null}=$props()
  const primary=isPrimary()
  let needsSetup=$state<boolean>()
  let initializing=$derived(needsSetup ?? ownerStatus?.initialized===false)
  let protectedTransport=$derived(ownerStatus?.protected ?? (typeof location!=='undefined' && location.protocol==='https:'))
  let catalog:ProjectSnapshot|null=$state(null)
  let menuView=$state<{canRestore:()=>boolean}>()
  let currentProject=$derived(catalog?.activeProject ?? catalog?.projects.find(p=>p.id===catalog?.environment.projectId))
  let workTarget=$state<WorkTarget>()
  let resumeFocus=$state<ClientContext & {projectId:string;workspaceId:string;focusId:string}>()
  let projectLocation=$state<WorkLocation>()
  let returnToSkills=false
  let selectedProject=$state('')
  let menuRequest:MenuRequest|null=$state(null)
  let projectView=$state<Pick<ProjectInteractionsV1,'focusEnvironment'|'flushViewport'> & Partial<ProjectInteractionsV1>>()
  const departures=new ProjectDepartureGate()
  async function guardDeparture(target:ProjectDeparture, action:()=>Promise<void>){
    if(busy)return
    const view=projectView
    try{
      await departures.run(()=>view?.prepareDeparture?.(target) ?? Promise.resolve(true),
        ()=>view===projectView && hasSession(),action)
    }catch{
      message='Could not finish the Project change. Review your draft and retry.'
      view?.focusEnvironment()
    }
  }
  function resumeEnvironment(){
    if(projectView)projectView.focusEnvironment()
    else menuRequest={target:'restore'}
  }
  let profile: Profile | null = $state(null)
  let draftOwner = $state<ClientContext>()
  let settings: Settings | null = $state(null)
  let trees: Trees | null = $state(null)
  let reminders:Reminder[]=$state([])
  async function load(active:()=>boolean=()=>true) {
    const start=await readClientContext()
    const [current, options, skills, interests, notes, records, projects] = await Promise.all([readProfile(), readSettings(), readDirectory("skills"), readDirectory("interests"),readDirectory("notes"),readReminders(),readProjects()])
    const context=await readClientContext()
    if(!active())return false
    if(context.profileId!==current.id || context.contextId!==start.contextId || context.generation!==start.generation || context.profileId!==start.profileId){
      if(!primary)releaseProfile()
      throw new RequestError(409,'profile_changed')
    }
    const sameGeneration=draftOwner?.generation===context.generation && draftOwner.contextId===context.contextId
    if(!sameGeneration || draftOwner?.profileId!==context.profileId)draftOwner=context
    catalog=projects
    if(profile?.id!==current.id){selectedProject='';menuRequest=null}
    const latestNotes=sameGeneration && profile?.id===current.id && trees && trees.notes.revision>notes.revision ? trees.notes : notes
    trees = {skills, interests, notes:latestNotes}
    reminders=records
    profile = current
    settings = options
    return true
  }
  async function refreshNotes(){
    const owner=profile?.id
    const notes=await readDirectory('notes')
    if(owner && profile?.id===owner && trees && notes.revision>=trees.notes.revision)trees={...trees,notes}
  }
  function releaseProfile(){
    returnToSkills=false; workTarget=undefined
    resumeFocus=undefined
    projectLocation=undefined
    draftOwner=undefined
    profile=null
    settings=null
    trees=null
    catalog=null
    reminders=[]
    selectedProject=''
    menuRequest=null
  }
  let code = $state('')
  let message = $state('')
  let busy = $state(false)
  let canReload = $state(false)
  let stopped = $state(false)
  let launchInput = $state<HTMLInputElement>()
  let primaryStatus=$state<''|'authentication'|'scope'|'offline'|'maintenance'>('')
  let choices=$state<Profile[]|null>(null)
  let access=$state<PrimaryAccess>()
  let accessDialog=$state<HTMLDialogElement>()
  let retiringContext=$state(false)
  let pollOwner=$derived(primary && draftOwner && profile ? JSON.stringify(draftOwner) : '')
  let previewOwner=$state('')
  let changeReadPending=false

  async function readChanges(cursor:number){
    changeReadPending=true
    try{
      const change=await primaryChanges(cursor)
      return primaryStatus==='maintenance'?{...change,changed:true}:change
    }
    finally{changeReadPending=false}
  }

  $effect(()=>{
    if(accessDialog && !accessDialog.open){
      accessDialog.showModal()
      access?.focusAccess()
    }
  })

  $effect(()=>{
    if(primaryStatus)previewOwner=''
  })

  function authenticationRequired(reason:string){
    if(primaryStatus==='authentication' && !profile && !choices && message===reason)return
    accessDialog?.close()
    releaseProfile()
    primaryStatus='authentication'
    choices=null
    message=reason
    void tick().then(()=>access?.focusAccess())
  }

  function primaryFailure(err:unknown){
    if(err instanceof RequestError && err.status===401){
      if(!hasPrimaryOwnerSession())authenticationRequired('This owner session expired or was revoked. Sign in again to continue.')
      else if(profile && !choices){
        primaryStatus='scope'
        message='Choose a workspace to continue.'
      }
      return true
    }
    if(err instanceof RequestError && ['scope_denied','generation_changed','context_changed','profile_changed'].includes(err.message)){
      primaryStatus='scope'
      choices=null
      message='The current workspace changed. Choose where to work. Retained drafts stay in this browser.'
      return true
    }
    if(err instanceof RequestError && ['origin_denied','host_denied','forwarding_denied'].includes(err.message)){
      primaryStatus='offline'
      message='The host rejected this browser address. Open the configured HTTPS Primary Instance address.'
      return true
    }
    if(err instanceof RequestError && err.status===503 && err.message==='profile_maintenance'){
      primaryStatus='maintenance'
      choices=null
      message='The profile is temporarily unavailable for maintenance. Retry when the host is ready.'
      return true
    }
    if(err instanceof TypeError || err instanceof RequestError && err.status>=500){
      primaryStatus='offline'
      message='Could not reach the Primary Instance. The workspace is paused while the connection is unavailable.'
      return true
    }
    return false
  }

  function connected(){
    accessDialog?.close()
    primaryStatus=''
    choices=null
    message=''
  }
  function showChoices(profiles:Profile[]){
    choices=profiles
    if(primaryStatus==='authentication')primaryStatus=''
    message=''
    void tick().then(()=>access?.focusAccess())
  }

  function contextBusyMessage(){
    return navigator.locks
      ?'This workspace is open in another tab. Its availability will update automatically.'
      :`This workspace is still in use. After a browser restart, its availability can take up to ${browserLockExpirySeconds} seconds to update.`
  }

  function reconnectPrimary(initial=false){
    return perform(async()=>{
      try{
        if(primaryStatus!=='authentication')await refreshPrimaryIdentity()
        if(primaryStatus!=='scope' && hasSession() && await preparePrimaryTab()){
          if(await load())connected()
        }else showChoices(await primaryProfiles())
      }catch(err){
        if(initial && err instanceof RequestError && err.status===401)return
        if(err instanceof BrowserContextBusy){
          showChoices(await primaryProfiles())
          message=contextBusyMessage()
          return
        }
        throw err
      }
    })
  }

  function initializeOwner(credential:string,password:string){
    return perform(async()=>{
      try{
        await setupOwner(credential,password)
        needsSetup=false
        message='Owner password set. Sign in to continue.'
      }catch(err){
        const current=await readOwnerStatus().catch(()=>null)
        if(current?.initialized){
          needsSetup=false
          message='Owner setup is complete. Sign in to continue.'
          return
        }
        if(err instanceof RequestError && err.status===429)message='Too many setup attempts. Wait and try again.'
        else if(err instanceof RequestError && [400,401,403,422].includes(err.status))message='Owner setup failed. Check the setup credential and password requirements.'
        else message='Could not confirm setup. Check the connection and try again.'
      }
    })
  }

  function signInOwner(password:string,remember:boolean){
    return perform(async()=>{
      try{showChoices(await ownerLogin(password,remember))}
      catch(err){
        if(err instanceof RequestError && err.status===401)message='Owner sign-in failed. Check the password and try again.'
        else if(err instanceof RequestError && err.status===429)message='The host is limiting sign-in attempts. Wait and try again.'
        else if(!primaryFailure(err))message='The Primary Instance could not accept this sign-in.'
      }
    })
  }

  function choosePrimaryProfile(){
    if(menuView && !menuView.canRestore()){
      message='Finish or cancel the open editor before choosing a profile.'
      return Promise.resolve()
    }
    return perform(async()=>{showChoices(await primaryProfiles())})
  }

  async function refreshPrimaryProfiles(){
    await perform(async()=>{choices=await primaryProfiles()})
    await tick()
    access?.focusAccess()
  }

  function selectOwnerProfile(id:string){
    return perform(async()=>{
      try{
        await selectPrimaryContext(id)
        releaseProfile()
        if(await load())connected()
      }catch(err){
        if(err instanceof BrowserContextBusy){
          message=contextBusyMessage()
        }else if(err instanceof RequestError && err.status===429){
          message='The host reached its workspace limit. Resume or discard a saved workspace.'
        }else if(!primaryFailure(err)){
          message='This browser could not open the workspace. Try again when it is available.'
        }
      }
    })
  }

  async function restorePreviousLocation(work:PreviousWork,context:ClientContext){
    if(!work.projectId || context.generation!==work.generation || !catalog)return
    const project=catalog.projects.find(project=>project.id===work.projectId) ?? catalog.activeProject
    if(!project || project.id!==work.projectId || catalog.environment.projectId && catalog.environment.projectId!==work.projectId)return
    if(!catalog.environment.projectId){
      if(project.initiated)return
      await launchProject(project,catalog.environment)
      catalog=await readProjects()
    }
    const {environment,workspaces}=catalog
    if(environment.projectId!==work.projectId || !work.workspaceId || !workspaces?.entries.some(row=>row.id===work.workspaceId))return
    if(workspaces.selected!==work.workspaceId){
      const selected=await writeWorkspace(environment,workspaces.revision,{action:'select',id:work.workspaceId})
      catalog={...catalog,workspaces:selected}
    }
    if(work.focusId && catalog.workspaces?.selected===work.workspaceId)
      resumeFocus={...context,projectId:work.projectId,workspaceId:work.workspaceId,focusId:work.focusId}
  }
  function onPriorWork(location:WorkLocation){
    if(location.projectId!==currentProject?.id || location.workspaceId!==catalog?.workspaces?.selected)return
    projectLocation=location
    if(resumeFocus?.projectId===location.projectId && resumeFocus?.workspaceId===location.workspaceId)resumeFocus=undefined
  }
  function currentWorkLocation():WorkLocation{
    const project=currentProject
    const workspaces=catalog?.workspaces
    const workspace=workspaces?.entries.find(row=>row.id===workspaces.selected)
    if(!project)return {}
    if(projectLocation?.projectId===project.id && projectLocation?.workspaceId===workspace?.id)return projectLocation
    return {projectId:project.id,projectName:project.name,workspaceId:workspace?.id,workspaceName:workspace?.name}
  }
  let recordedLocation=''
  let writeLocationQueue=Promise.resolve()
  $effect(()=>{
    const owner=draftOwner
    if(!primary || !owner || !catalog || busy || choices || primaryStatus || !hasSession() || resumeFocus)return
    const location=currentWorkLocation()
    const stamp=JSON.stringify([owner,location])
    if(recordedLocation===stamp)return
    recordedLocation=stamp
    writeLocationQueue=writeLocationQueue.then(async()=>{
      if(draftOwner!==owner || recordedLocation!==stamp || !hasSession())return
      try{await writePreviousLocation(location)}
      catch{if(recordedLocation===stamp)recordedLocation=''}
    })
  })

  function leaveWorkspace(){
    if(menuView && !menuView.canRestore()){
      message='Finish or cancel the open editor before leaving the workspace.'
      return Promise.resolve()
    }
    return guardDeparture('park',()=>perform(async()=>{
      await projectView?.flushViewport()
      await writeLocationQueue
      await writePreviousLocation(currentWorkLocation())
      await parkPrimaryContext()
      const profiles=settings?.profiles
      releaseProfile()
      primaryStatus=''
      showChoices(profiles ?? await primaryProfiles())
      message='Workspace saved for later. You are still signed in.'
    }))
  }

  function claimInactiveContext(work:PreviousWork){
    return perform(async()=>{
      try{
        const context=await resumeInactiveContext(work.contextId,work.profileId)
        releaseProfile()
        if(!await load())return
        try{await restorePreviousLocation(work,context)}
        catch(err){
          if(!(err instanceof RequestError && [400,404,409].includes(err.status) &&
            !['context_changed','generation_changed','profile_changed'].includes(err.message)))throw err
          catalog=await readProjects()
          connected()
          message='The saved location changed. Your current workspace is available.'
          return
        }
        connected()
        if(context.generation!==work.generation)message='This profile changed. Review any retained drafts before using them.'
      }catch(err){
        if(err instanceof BrowserContextBusy){
          message=contextBusyMessage()
        }else if(err instanceof RequestError && [403,404,409].includes(err.status)){
          message='This workspace is temporarily unavailable. The list will update automatically.'
        }else if(err instanceof RequestError && err.status===429){
          message='This browser session reached its workspace limit. Leave an open workspace, then try again.'
        }else if(!primaryFailure(err)){
          message='Could not open this saved workspace. Try again when it is available.'
        }
      }
    })
  }

  function chooserSessionRequired(){
    primaryFailure(new RequestError(401,'authentication_required'))
  }

  async function ownerSessionEnded(all:boolean){
    authenticationRequired(all?'All owner sessions ended. Sign in again to continue.':'The owner session ended. Sign in again to continue.')
  }

  onMount(()=>{
    if(!primary)return
    const recovered=()=>{
      choices=null
      primaryStatus='scope'
      message='Recovery completed. Choose a saved workspace or start fresh before editing.'
    }
    const sessionChanged=(event:StorageEvent)=>{
      if(isPrimarySessionStorageEvent(event) && (profile || choices) && !hasPrimaryOwnerSession())
        primaryFailure(new RequestError(401,'authentication_required'))
    }
    window.addEventListener('portfolio-primary-recovered',recovered)
    window.addEventListener('storage',sessionChanged)
    return ()=>{
      window.removeEventListener('portfolio-primary-recovered',recovered)
      window.removeEventListener('storage',sessionChanged)
    }
  })

  $effect(()=>{
    const identity=pollOwner
    previewOwner=''
    if(!identity)return
    const continuing=()=>pollOwner===identity && !choices && primaryStatus!=='authentication' &&
      primaryStatus!=='scope' && hasSession()
    return untrack(()=>pollPrimaryChanges({
      read:readChanges,
      ready:()=>continuing() && !changeReadPending && !busy && !departures.pending,
      resnapshot:async active=>{
        busy=true
        try{
          if(!await load(()=>active() && continuing()))return false
          if(!active())return false
          if(primaryStatus==='offline' || primaryStatus==='maintenance')connected()
          window.dispatchEvent(new Event('portfolio-sources-changed'))
          window.dispatchEvent(new Event('portfolio-composition-changed'))
          return true
        }finally{busy=false}
      },
      observed:change=>{
        if(continuing())previewOwner=change.replacementPreview?identity:''
      },
      failed:err=>{
        if(pollOwner!==identity || choices || primaryStatus==='authentication')return
        if(!primaryFailure(err)){
          primaryStatus='offline'
          message='Could not verify the current workspace. Portfolio will retry the connection.'
        }
      },
    }))
  })

  async function perform(action: () => Promise<void>) {
    if (busy) return
    busy = true
    message = ''
    try { await action() } catch (err) {
      if(primary && primaryFailure(err))return
      if (err instanceof RequestError && err.status === 401) {
        if (!hasSession()) releaseProfile()
        if (err.message === 'launch_denied') {
          message = 'Launch code invalid, expired or already used. Restart Portfolio for a new code.'
        } else if (!hasSession()) {
          message = 'This tab’s session is no longer valid. Use the tab that switched profiles or restart Portfolio for a new code.'
        }
      } else if (err instanceof RequestError && (err.status === 409 || err.message==='project_not_found')) {
        try { await load(); message = 'Content changed. Review the current selection and retry.' }
        catch {
          if (!hasSession()) releaseProfile()
          message = 'Could not reload the profile. Refresh to reconnect.'
        }
      } else if(err instanceof RequestError && err.message==='focus_not_found'){message='The selected source is no longer available.'
      } else if (err instanceof RequestError && err.status === 400) {
        if(err.message==='invalid_workspace')message='Check the Workspace name, selection or deletion confirmation.'
        else if(err.message==='last_workspace')message='Keep at least one Workspace in the Project.'
        else message = err.message==='invalid_project'?'Check the Project name or deletion confirmation.':err.message === 'invalid_reminder' ? 'Check the reminder title, description and schedule.' : err.message === 'invalid_directory' ? 'Check the entry, destination and URL. Links require an absolute HTTP or HTTPS address.' : err.message === 'invalid_bindings' ? 'Each action needs a distinct supported key.' : 'Check the profile name and confirmation. Names allow 1–80 characters without control characters.'
      } else { message = primary?'The Primary Instance could not complete this request. Review the current state before retrying.':'Could not reach the local profile. Check the Portfolio terminal and retry.' }
    } finally { busy = false; canReload = !profile && hasSession() }
  }
  // Other local windows receive only an invalidation signal. Each reader
  // resolves its own profile's identities through its authenticated session.
  onMount(()=>{
    if(typeof BroadcastChannel==='undefined')return
    const channel=new BroadcastChannel('portfolio-native-sources')
    const remote=new Event('portfolio-sources-changed')
    const notify=(event:Event)=>{if(event!==remote)channel.postMessage('refresh')}
    const composition=()=>channel.postMessage('composition')
    channel.onmessage=event=>{
      if(event.data==='refresh')window.dispatchEvent(remote)
      if(event.data==='composition')window.dispatchEvent(new Event('portfolio-composition-changed'))
    }
    window.addEventListener('portfolio-composition-committed',composition)
    window.addEventListener('portfolio-sources-changed',notify)
    return ()=>{
      window.removeEventListener('portfolio-sources-changed',notify)
      window.removeEventListener('portfolio-composition-committed',composition)
      channel.close()
    }
  })
  onMount(async () => {
    if(primary){
      if(!initializing)await reconnectPrimary(true)
    }else if(hasSession())await perform(async()=>{await load()})
    await tick()
    if(primary)access?.focusAccess()
    else launchInput?.focus()
  })
  async function reloadProject(){
    let loaded=false
    await perform(async()=>{await load();loaded=true})
    return loaded
  }
  function expired(){
    if(primary){
      if(!hasPrimaryOwnerSession())primaryFailure(new RequestError(401,'authentication_required'))
      return
    }
    if(!hasSession()){
      releaseProfile()
      message='Session closed. Use the active tab or restart Portfolio.'
    }
  }
  async function openProject(project:Project){
    const snapshot=catalog
    if(!snapshot)return
    await perform(async()=>{
      const environment=await launchProject(project,snapshot.environment)
      returnToSkills=false;workTarget=undefined
      selectedProject=project.id
      try {catalog=await readProjects()}
      catch(err){catalog={...snapshot,environment};throw err}
    })
  }
  async function openWorkTarget(target:WorkTarget,fromSkills=false,sourceId:string|undefined=undefined){
    const snapshot=catalog
    const owner=profile?.id
    if(!snapshot || !owner || busy || departures.pending || !hasSession())return false
    if(sourceId){
      if(!snapshot.environment.projectId && !menuView?.canRestore()){
        message='Finish or cancel the open System Menu editor before opening the location.'
        return false
      }
    }else{
      try{
        const candidates=fromSkills ? await readMilestones() : (await readAlerts()).map(row=>row.target)
        if(!candidates.some(row=>row && row.elementId===target.elementId && row.itemId===target.itemId && row.focusId===target.focusId && row.workspaceId===target.workspaceId && row.projectId===target.projectId)){
          message='The selected source is no longer available.'
          return false
        }
      }catch{expired();message='Could not verify the selected source.';return false}
    }
    const sameOrigin=()=>owner===profile?.id && hasSession() &&
      snapshot.environment.projectId===catalog?.environment.projectId &&
      snapshot.environment.revision===catalog.environment.revision &&
      snapshot.workspaces?.revision===catalog.workspaces?.revision
    if(!sameOrigin() || busy || departures.pending)return false
    const active=!!snapshot.environment.projectId
    const discard=!!snapshot.activeProject?.initiated
    if(active && !window.confirm(discard?'Discard this unfinished Project and open the source?':'Open the source in its Project Workspace?'))return false
    let opened=false
    await guardDeparture('workspace',()=>perform(async()=>{
      if(!sameOrigin())return
      await projectView?.flushViewport()
      if(!sameOrigin())return
      const next=await navigateWork(snapshot.environment,snapshot.workspaces?.revision ?? 0,target,active,discard,sourceId)
      if(owner!==profile?.id || !hasSession())return
      if(sourceId)opened=true
      const fresh=await readProjects()
      if(owner!==profile?.id || !hasSession())return
      if(fresh.environment.revision!==next.revision){catalog=fresh;return}
      returnToSkills=fromSkills || (active && returnToSkills)
      workTarget={...target}
      catalog=fresh
      opened=true
    }))
    return opened
  }
  async function openProfileReminder(id:string){
    const owner=profile?.id
    if(!owner || busy || departures.pending)return false
    try{
      const alerts=await readAlerts()
      if(owner!==profile?.id || busy || departures.pending)return false
      if(!alerts.some(row=>row.source==='profile' && row.id===id)){message='The profile reminder alert is no longer available.';return false}
    }catch{expired();message='Could not verify the profile reminder.';return false}
    if(currentProject && !window.confirm(currentProject.initiated?'Discard this unfinished Project and open the profile reminder?':'Return to the System Menu to open the profile reminder?'))return false
    await showMenu('reminders',!!currentProject?.initiated,id)
    if(catalog?.environment.projectId || owner!==profile?.id)return false
    try{const latest=await readReminders();if(!owner || owner!==profile?.id || catalog?.environment.projectId)return false;reminders=latest}catch{expired();message='Could not refresh profile reminders.';return false}
    menuRequest={target:'reminders',entryId:id}
    return true
  }
  async function updateWorkspace(revision:number, command:WorkspaceCommand){
    const snapshot=catalog
    let saved=false
    if(snapshot)await guardDeparture('workspace',()=>perform(async()=>{
      await projectView?.flushViewport()
      const workspaces=await writeWorkspace(snapshot.environment,revision,command)
      catalog={...snapshot,workspaces}
      workTarget=undefined
      saved=true
    }))
    if(!saved && !departures.pending)projectView?.focusEnvironment()
    return saved
  }
  async function showMenu(target:MenuRequest['target'],discardConfirmed=false,reminderId=''){
    const snapshot=catalog
    if(!snapshot || busy)return
    if(!snapshot.environment.projectId){menuRequest={target};return}
    await guardDeparture(target==='settings'?'settings':'menu',()=>perform(async()=>{
      await projectView?.flushViewport()
      const fresh=await readProjects()
      if(fresh.environment.revision!==snapshot.environment.revision){catalog=fresh;return}
      const discard=!!fresh.activeProject?.initiated
      if(discard && !discardConfirmed){
        if(target!=='settings'){message='Review the unfinished Project before returning to the System Menu.';return}
        if(!window.confirm('Discard this unfinished Project and return to the System Menu?'))return
      }
      const environment=await returnFromProject(snapshot.environment,discard,reminderId)
      selectedProject=discard ? '' : snapshot.environment.projectId
      menuRequest={target:target==='restore'?(returnToSkills?'skills':'projects'):target,folderId:fresh.activeProject?.folderId}
      workTarget=undefined;returnToSkills=false
      catalog={...fresh,activeProject:undefined,workspaces:undefined,environment}
    }))
    if(!departures.pending && catalog?.environment===snapshot.environment)projectView?.focusEnvironment()
  }
  // Reconcile after another authenticated tab changed the environment.
  let focusRead=0
  async function resume(){
    if(primary)return
    const sequence=++focusRead
    const before=catalog
    if(!before || !profile || busy || departures.pending)return
    try{
      const latest=await readProjects()
      if(sequence!==focusRead || catalog!==before || busy || departures.pending)return
      if(projectView && (latest.environment.revision!==before.environment.revision || latest.workspaces?.selected!==before.workspaces?.selected)){
        await guardDeparture(latest.environment.projectId?'workspace':'menu',async()=>{
          if(sequence===focusRead && catalog===before)catalog=latest
        })
      }else catalog=latest
    }catch(err){
      if(err instanceof RequestError && err.status===401)expired()
    }
  }
  function signIn(event: SubmitEvent) {
    event.preventDefault()
    void perform(async () => {
      const value = code.trim()
      code = ''
      await unlock(value)
      await load()
    })
  }
  function save(name: string) {
    return change(async () => { if (profile) await renameProfile(name, profile.revision) }, 'Display name saved.')
  }
  function change(job:()=>Promise<unknown>,success:string,onError:((error:unknown)=>boolean)|undefined=undefined) {
    return perform(async()=>{
      try{await job()}
      catch(err){if(onError?.(err))return;throw err}
      await load()
      message=success
    })
  }
  function switchTo(id:string) {
    return perform(async()=>{
      await switchProfile(id)
      releaseProfile()
      await load()
      message='Profile switched.'
    })
  }
  function stop() {
    if(primary)return Promise.resolve()
    return perform(async()=>{
      await shutDown(); releaseProfile()
      stopped=true
    })
  }
  function signOut() {
    return perform(async () => {
      await logout()
      if(primary){
        authenticationRequired('Signed out of this browser.')
      }else{
        releaseProfile();message = 'Session closed. Restart Portfolio for a new launch code.'
        await tick();launchInput?.focus()
      }
    })
  }
</script>

<svelte:window onfocus={resume}/>

{#snippet primaryControls()}
  {#if !choices && (primaryStatus==='offline' || primaryStatus==='scope' || primaryStatus==='maintenance')}
    <h1>{primaryStatus==='maintenance'?'Profile maintenance':primaryStatus==='offline'?'Connection interrupted':'Choose where to work'}</h1>
    <p role="status">{message}</p>
    <button class="primary" disabled={busy} onclick={()=>reconnectPrimary()}>{primaryStatus==='scope'?'Show available workspaces':primaryStatus==='maintenance'?'Retry profile':'Retry connection'}</button>
  {:else}
    <PrimaryAccess bind:this={access} profiles={choices} {busy} {message} {initializing} {protectedTransport} setup={initializeOwner}
      signIn={signInOwner} select={selectOwnerProfile} {signOut} claim={claimInactiveContext} sessionRequired={chooserSessionRequired}
      refreshProfiles={refreshPrimaryProfiles} bind:retiring={retiringContext}/>
    {#if profile && choices && !primaryStatus}
      <button disabled={busy || retiringContext} onclick={connected}>Back to current profile</button>
    {/if}
  {/if}
{/snippet}

{#if primary}
  <p class:unprotected={!protectedTransport} class="transport-status">{protectedTransport?'Protected HTTPS':'Unprotected LAN HTTP'}</p>
{/if}

{#if profile && settings && trees && catalog}
  {#if primary}
    <div class="recovery-advisory" role="status">
      {#if previewOwner && previewOwner===pollOwner && !primaryStatus && !choices}
        <p>A recovery preview is available for this profile. Editing can continue.</p>
      {/if}
    </div>
  {/if}
  {#key JSON.stringify([profile.id,draftOwner?.contextId,draftOwner?.generation])}
    {#if currentProject}
      {#key catalog.environment.revision}
      <ProjectEnvironment {draftOwner} {...{draftStorage:createPersistentDraftStorage,onPriorWork,resumeFocus,onLeaveWorkspace:primary?leaveWorkspace:undefined}} target={workTarget} workspaces={catalog.workspaces} update={updateWorkspace} environment={catalog.environment} {expired} reload={reloadProject} bind:this={projectView} {profile} project={currentProject} bindings={settings.preferences.bindings} {busy} {message}/>
      {/key}
    {:else}
      <SystemMenu bind:this={menuView} onWorkTarget={(target)=>openWorkTarget(target,true)} projectCatalog={catalog} {selectedProject} launchProject={openProject} {menuRequest} {reminders} {expired} {profile} {settings} {trees} {save} {change} {switchTo} {stop} {signOut} {busy} {message}
        {primary} {choosePrimaryProfile} {ownerSessionEnded} {leaveWorkspace}/>
    {/if}
    {#if Overlay}
      <Overlay canRestore={()=>!currentProject && !busy && hasSession() && menuView?.canRestore()===true}
        onProfileReminder={openProfileReminder} onWorkTarget={target=>openWorkTarget(target)}
        onManagedLocation={(sourceId,target)=>openWorkTarget(target,false,sourceId)}
        notes={trees.notes} {refreshNotes} environment={catalog.environment} {settings} {busy} {expired}
        onEnterOverlay={()=>projectView?.enterOverlay?.()} onResumeEnvironment={resumeEnvironment}
        unfinishedProject={!!currentProject?.initiated} onMenu={discardConfirmed=>showMenu('restore',discardConfirmed)} onSettings={()=>showMenu('settings')}/>
    {/if}
  {/key}
  {#if primary && (primaryStatus || choices)}
    <dialog class="primary-access" aria-label="Primary Instance connection" bind:this={accessDialog}
      onkeydown={event=>event.stopPropagation()} oncancel={event=>{event.preventDefault();if(!primaryStatus && !busy && !retiringContext)connected()}}>
      {@render primaryControls()}
    </dialog>
  {/if}
{:else if primary}
  <section class="unlock" class:workspace-chooser={choices}>
    {@render primaryControls()}
  </section>
{:else if stopped}
  <section class="unlock"><h1>Portfolio is shut down</h1><p>Relaunch from the terminal to open a new session.</p></section>
{:else}
  <section class="unlock">
    <p class="brand">Portfolio</p>
    <h1>Open local profile</h1>
    {#if canReload}
      <button disabled={busy} onclick={()=>perform(async()=>{await load()})}>Reload local profile</button>
    {:else}
    <form onsubmit={signIn}>
      <label for="launch">One-time code from your Portfolio terminal</label>
      <input id="launch" type="password" autocomplete="off" spellcheck="false" bind:this={launchInput} bind:value={code} required maxlength="64"/>
      <button class="primary" disabled={busy}>Open System Menu</button>
    </form>
    {/if}
    <p role="status">{message}</p>
    <ApplicationInformation/>
  </section>
{/if}

<style>
  .transport-status {flex:none;margin:0;padding:.2rem 1rem;background:var(--paper);border-bottom:1px solid var(--line);font-size:.8rem}
  .unprotected {font-weight:600}
  .workspace-chooser {width:min(100% - 2rem,38rem)}
  .recovery-advisory {flex:none}
  .recovery-advisory p {margin:0;padding:.3rem 1rem;background:var(--paper);border-bottom:1px solid var(--line)}
  .primary-access {width:min(36rem,calc(100% - 2rem));max-height:calc(100% - 2rem);padding:1rem;overflow:auto;border:1px solid var(--line);border-radius:.45rem;background:var(--paper);color:inherit}
  .primary-access::backdrop {background:#243631}
</style>
