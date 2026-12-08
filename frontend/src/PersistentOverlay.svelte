<script module lang="ts">
  const presentedAlertOccurrences=new Set<string>()
</script>
<script lang="ts">
  import {onMount,tick} from 'svelte'
  import {acknowledgeAlert,readAlerts,readClientContext,RequestError,setQuickNoteDestination,writeDirectory,type WorkTarget} from './api'
  import {boundKey,isTextEntry,keyAction,overlayVisit} from './navigation'
  import {overlayMenuAction} from './overlay-menu'
  import SourceManager from './SourceManager.svelte'
  import QuickNote from './QuickNote.svelte'
  import WorkAlerts from './WorkAlerts.svelte'
  import type {OverlayAlert} from './WorkAlerts.svelte'
  import SourceLinks from './SourceLinks.svelte'
  import TimerPanel from './TimerPanel.svelte'
  import {defaultDeviceAlerts,deviceAlertKey,readDeviceAlerts,visibleDeviceAlerts,writeDeviceAlerts,type DeviceAlertPreferences} from './device-alert-preferences'
  import {alertAudioRunning,alertSoundTracker,playAlertAudio,stopAlertAudio,unlockAlertAudio} from './alert-sound'
  import type {ShellOverlayProps} from './shell'

  let {notes,refreshNotes,environment,unfinishedProject,settings,busy,expired,onEnterOverlay,onResumeEnvironment,onMenu,onSettings,onWorkTarget,onManagedLocation,onProfileReminder,canRestore}:ShellOverlayProps=$props()
  let footer:HTMLElement
  let home:HTMLButtonElement
  let quickNoteButton:HTMLButtonElement
  let dataButton:HTMLButtonElement
  let alertsButton:HTMLButtonElement
  let surface=$state<''|'note'|'sources'|'alerts'|'shortcuts'|'timer'>('')
  let menuPending=$state(false)
  let settingsButton:HTMLButtonElement
  let active=$state(false)
  let alerts=$state<OverlayAlert[]>()
  let alertsUnavailable=$state(false)
  let alertPending=$state(false)
  let acknowledging=$state(false)
  let acknowledgmentError=$state('')
  let locationPending=$state(false)
  let recoveryEnding=$state(false)
  let deviceAlerts=$state({...defaultDeviceAlerts})
  let deviceAlertError=$state('')
  let soundReady=$state(alertAudioRunning())
  let soundError=$state('')
  let visibleAlerts=$derived(visibleDeviceAlerts(alerts ?? [],deviceAlerts))
  let unacknowledged=$derived(alerts?.filter(alert=>!alert.acknowledged).length)
  let keys=$derived(settings.preferences.bindings)
  const visit=overlayVisit(()=>onEnterOverlay?.())
  let mounted=false
  let alertTimer:ReturnType<typeof setTimeout>
  let alertReadPending=false
  let alertVersion=0
  let soundRequest=0
  const soundFeed=alertSoundTracker(presentedAlertOccurrences)

  function resetSoundFeed(){
    soundFeed.reset()
    stopAlertAudio()
  }

  function presentAlertSound(rows:OverlayAlert[]){
    soundReady=alertAudioRunning()
    const foreground=document.visibilityState==='visible' && document.hasFocus()
    if(soundFeed.observe(rows,deviceAlerts,foreground) && soundReady){
      try{playAlertAudio()}
      catch{soundError='The browser could not play the alert sound.'}
    }
  }

  async function refreshAlerts(){
    clearTimeout(alertTimer)
    if(!mounted || alertReadPending)return
    if(recoveryEnding || acknowledging){alertTimer=setTimeout(refreshAlerts,5000);return}
    const version=alertVersion
    alertReadPending=true
    try{
      const rows=await readAlerts()
      if(mounted && !recoveryEnding && version===alertVersion){
        alerts=rows
        alertsUnavailable=false
        presentAlertSound(rows)
      }
    }catch(err){
      if(mounted && !recoveryEnding && version===alertVersion){
        alertsUnavailable=true
        resetSoundFeed()
        if(err instanceof RequestError && err.status===401)expired()
      }
    }finally{
      alertReadPending=false
      if(mounted){
        if(version!==alertVersion)void refreshAlerts()
        else alertTimer=setTimeout(refreshAlerts,5000)
      }
    }
  }

  function refreshChangedAlerts(){
    alertVersion++
    void refreshAlerts()
  }

  onMount(()=>{
    mounted=true
    function loadDeviceAlerts(){
      try{
        const next=readDeviceAlerts(window.localStorage)
        if(next.sound!==deviceAlerts.sound)resetSoundFeed()
        deviceAlerts=next
        deviceAlertError=''
      }
      catch{deviceAlertError='Could not load alert display preferences for this browser.'}
    }
    const storageChanged=(event:StorageEvent)=>{if(event.key===deviceAlertKey || event.key===null)loadDeviceAlerts()}
    loadDeviceAlerts()
    void refreshAlerts()
    window.addEventListener('portfolio-timer-changed',refreshChangedAlerts)
    window.addEventListener('storage',storageChanged)
    const resetEvents=['blur','focus','offline','online']
    for(const name of resetEvents)window.addEventListener(name,resetSoundFeed)
    document.addEventListener('visibilitychange',resetSoundFeed)
    return ()=>{
      mounted=false;clearTimeout(alertTimer)
      resetSoundFeed()
      window.removeEventListener('portfolio-timer-changed',refreshChangedAlerts)
      window.removeEventListener('storage',storageChanged)
      for(const name of resetEvents)window.removeEventListener(name,resetSoundFeed)
      document.removeEventListener('visibilitychange',resetSoundFeed)
    }
  })

  function changeDeviceAlert(kind:keyof DeviceAlertPreferences,enabled:boolean){
    const next={...deviceAlerts,[kind]:enabled}
    deviceAlerts=next
    try{writeDeviceAlerts(window.localStorage,next);deviceAlertError=''}
    catch{deviceAlertError='This browser could not save the alert preference. The change applies in this tab until reload.'}
  }

  async function enableAlertSound(){
    const request=++soundRequest
    resetSoundFeed()
    soundError=''
    try{
      const running=await unlockAlertAudio()
      if(mounted && request===soundRequest && deviceAlerts.sound){
        soundReady=running
        if(!running)soundError='The browser could not enable alert sound in this tab.'
      }
    }catch{
      if(mounted && request===soundRequest && deviceAlerts.sound){
        soundReady=false
        soundError='The browser could not enable alert sound in this tab.'
      }
    }
  }

  function changeAlertSound(enabled:boolean){
    changeDeviceAlert('sound',enabled)
    if(enabled)void enableAlertSound()
    else{
      soundRequest++
      soundError=''
      resetSoundFeed()
    }
  }

  async function finishSurface(resume=true){
    surface=''
    await tick()
    visit.leave()
    if(resume && footer?.isConnected)onResumeEnvironment()
  }

  async function openManagedLocation(sourceId:string,target:WorkTarget){
    if(locationPending || !onManagedLocation)return false
    locationPending=true
    try{
      const opened=await onManagedLocation(sourceId,target)
      if(!opened && footer?.isConnected)onEnterOverlay?.()
      return opened
    }finally{locationPending=false}
  }

  function canOpenAlert(alert:OverlayAlert){
    if(alert.source==='timer')return true
    return alert.source==='profile'?!!onProfileReminder:!!(alert.target && onWorkTarget)
  }
  async function openAlert(alert:OverlayAlert){
    if(surface!=='alerts' || busy || alertPending || alertsUnavailable || !visibleAlerts.includes(alert) || !canOpenAlert(alert))return
    if(alert.source==='timer'){surface='timer';return}
    alertPending=true
    await finishSurface()
    try{
      if(alert.source==='profile')await onProfileReminder?.(alert.id)
      else if(alert.target)await onWorkTarget?.(alert.target)
    }finally{alertPending=false}
  }

  async function acknowledge(alert:OverlayAlert){
    const {id,occurrence}=alert
    if(surface!=='alerts' || busy || acknowledging || alertsUnavailable || !visibleAlerts.includes(alert) || !occurrence || alert.acknowledged)return
    acknowledging=true
    acknowledgmentError=''
    alertVersion++
    try{
      await acknowledgeAlert(id,occurrence)
      if(mounted && !recoveryEnding && alerts)alerts=alerts.map(row=>row.id===id && row.occurrence===occurrence ? {...row,acknowledged:true} : row)
    }catch(err){
      if(mounted && !recoveryEnding){
        if(err instanceof RequestError && err.status===401)expired()
        acknowledgmentError='Could not confirm acknowledgment. Check the refreshed alert before trying again.'
      }
    }finally{
      acknowledging=false
      void refreshAlerts()
    }
  }

  function enterOverlay(){
    visit.enter()
    // Pointer activation can leave focus in the Project on some browsers.
    void tick().then(()=>{
      if(!surface && !footer?.contains(document.activeElement))visit.leave()
    })
  }

  function pointerEntry(event:PointerEvent){
    if(event.button===0 && event.target instanceof Element && event.target.closest('button:not(:disabled)'))enterOverlay()
  }

  function activate(action:()=>void){
    if(busy || locationPending)return
    enterOverlay()
    action()
  }

  const requestMenu=overlayMenuAction(pending=>{menuPending=pending})
  function openMenu(){
    void requestMenu({
      projectId:environment.projectId,unfinishedProject,
      confirm:message=>window.confirm(message),
      resume:()=>{visit.leave();onResumeEnvironment()},
      onMenu
    })
  }

  function navigate(event:KeyboardEvent){
    if(surface)return
    const key=boundKey(event.key,keys)
    const owned=event.target instanceof Node && footer.contains(event.target)
    if(!owned && key!=='/')return
    const action=keyAction(event,isTextEntry(event.target),owned,false,key)
    if(!action)return
    event.preventDefault()
    event.stopImmediatePropagation()
    switch(action){
      case 'toggle':
        if(owned)onResumeEnvironment()
        else {enterOverlay();home.focus()}
        break
      case 'returnMenu': onResumeEnvironment();break
      case 'overlayMove': {
        const controls=[home,quickNoteButton,dataButton,alertsButton,settingsButton]
        const index=controls.findIndex(control=>control===event.target)
        const next=Math.max(0,Math.min(controls.length-1,index+(key==='ArrowLeft'?-1:1)))
        controls[next].focus()
        break
      }
      case 'control': if(event.target instanceof HTMLButtonElement)event.target.click();break
    }
  }
</script>

<svelte:window onkeydown={navigate}/>
<footer class="persistent-overlay" bind:this={footer} class:active aria-label="Persistent Overlay"
  onpointerdown={pointerEntry}
  onfocusin={()=>{visit.enter();active=true}}
  onfocusout={(event)=>{
    if(footer.contains(event.relatedTarget as Node))return
    active=false
    if(!surface)visit.leave()
  }}>
  <button bind:this={home} aria-disabled={busy || menuPending} onclick={()=>activate(openMenu)}>Menu</button>
  <button bind:this={quickNoteButton} aria-haspopup="dialog" aria-disabled={busy} onclick={()=>activate(()=>{surface='note'})}>Quick Note</button>
  <button bind:this={dataButton} aria-haspopup="dialog" aria-disabled={busy} onclick={()=>activate(()=>{surface='sources'})}>Data Management</button>
  <button aria-haspopup="dialog" aria-disabled={busy} onclick={()=>activate(()=>{surface='shortcuts'})}>Shortcuts</button>
  <button aria-haspopup="dialog" aria-disabled={busy} onclick={()=>activate(()=>{surface='timer'})}>Countdown</button>
  <button bind:this={alertsButton} aria-haspopup="dialog" aria-disabled={busy || alertPending}
    onclick={()=>activate(()=>{soundReady=alertAudioRunning();surface='alerts'})}>Alerts</button>
  <div class="overlay-status">
    <span role="status">{!alertsUnavailable && unacknowledged ? unacknowledged+' unacknowledged alert'+(unacknowledged===1?'':'s') : ''}</span>
    {#if settings.preferences.showOverlayHints}
      <span class="shortcut">{active ? keys.ArrowLeft+' '+keys.ArrowRight+' controls · '+keys['/']+(environment.projectId?' Project':' Menu') : keys['/']+' Overlay'}</span>
    {/if}
  </div>
  <button bind:this={settingsButton} aria-disabled={busy} onclick={()=>activate(onSettings)}>Settings</button>
</footer>

{#if surface==='note'}
  <QuickNote {notes} {busy} {refreshNotes} {expired} readContext={readClientContext} defaultDestination={notes.quickNoteDestination ?? ''}
    saveNote={(parent,body,revision)=>writeDirectory('notes',revision,{action:'create',kind:'text',parent,body})}
    saveDefault={id=>setQuickNoteDestination(notes.revision,id)} finish={finishSurface}/>
{:else if surface==='sources'}
  <SourceManager {busy} {expired} backBinding={keys.Escape} finish={finishSurface}
    onManagedLocation={onManagedLocation?openManagedLocation:undefined}
    canRestore={!environment.projectId} prepareRecovery={()=>!environment.projectId && (canRestore?.() ?? false)}
    onSessionEnding={ending=>{recoveryEnding=ending;resetSoundFeed();refreshChangedAlerts()}}/>
{:else if surface==='alerts'}
  <WorkAlerts alerts={visibleAlerts} unavailable={alertsUnavailable} {busy} backBinding={keys.Escape}
    preferences={deviceAlerts} preferencesError={deviceAlertError} changePreference={changeDeviceAlert}
    {soundReady} {soundError} changeSound={changeAlertSound} enableSound={enableAlertSound}
    canOpen={canOpenAlert} open={openAlert} close={finishSurface} {unacknowledged} {acknowledging} {acknowledgmentError} {acknowledge}/>
{:else if surface==='shortcuts'}
  <SourceLinks context="overlay" ownerId="" {busy} {expired} backBinding={keys.Escape} finish={finishSurface}/>
{:else if surface==='timer'}
  <TimerPanel {busy} {expired} backBinding={keys.Escape} finish={finishSurface}/>
{/if}
