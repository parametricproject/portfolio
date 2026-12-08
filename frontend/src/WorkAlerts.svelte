<script module lang="ts">
  import type {NativeAlert} from './focus-contract'
  export type OverlayAlert = NativeAlert | (Omit<NativeAlert,'source'> & {source:'timer'})
</script>
<script lang="ts">
  import {onMount,tick} from 'svelte'
  import {isTextEntry,sourceDialogKey} from './navigation'
  import {deviceAlertLabels,type DeviceAlertKind,type DeviceAlertPreferences} from './device-alert-preferences'

  let {alerts,unavailable,busy,backBinding,canOpen,open,close,preferences,preferencesError,changePreference,
    unacknowledged,acknowledging=false,acknowledgmentError,acknowledge,changeSound,enableSound,soundReady=false,soundError}:{
    alerts:OverlayAlert[];unavailable:boolean;busy:boolean;backBinding:string
    canOpen:(alert:OverlayAlert)=>boolean;open:(alert:OverlayAlert)=>void;close:()=>void
    preferences?:DeviceAlertPreferences;preferencesError?:string
    changePreference?:(kind:DeviceAlertKind,enabled:boolean)=>void
    changeSound?:(enabled:boolean)=>void;enableSound?:()=>void;soundReady?:boolean;soundError?:string
    unacknowledged?:number;acknowledging?:boolean;acknowledgmentError?:string
    acknowledge?:(alert:OverlayAlert)=>Promise<void>
  }=$props()
  const kinds=Object.keys(deviceAlertLabels) as DeviceAlertKind[]
  let dialog:HTMLDialogElement
  let dismiss:HTMLButtonElement
  onMount(()=>{
    dialog.showModal()
    dismiss.focus()
  })
  function keyboard(event:KeyboardEvent){
    event.stopPropagation()
    const action=sourceDialogKey(event,isTextEntry(event.target),event.target instanceof HTMLButtonElement,backBinding)
    if(!action)return
    event.preventDefault()
    if(action==='close')close()
  }

  async function acknowledgeRow(alert:OverlayAlert,button:HTMLButtonElement){
    const restoreFocus=document.activeElement===button
    const row=button.closest('li')
    await acknowledge?.(alert)
    await tick()
    if(!restoreFocus || !dialog?.open || (document.activeElement!==document.body && document.activeElement!==button))return
    const control=button.isConnected && !button.disabled ? button : row?.querySelector<HTMLButtonElement>('button:not(:disabled)') ?? dismiss
    control.focus()
  }
</script>

<dialog bind:this={dialog} class="work-alerts" aria-labelledby="work-alert-title"
  onkeydown={keyboard} oncancel={event=>{event.preventDefault();close()}}>
  <h2 id="work-alert-title">Alerts</h2>
  <button bind:this={dismiss} onclick={close}>Close</button>
  {#if acknowledge && !unavailable && unacknowledged!==undefined}
    <p role="status">{unacknowledged} unacknowledged {unacknowledged===1?'alert':'alerts'} across browsers.</p>
  {/if}
  {#if preferences}
    <fieldset>
      <legend>Show alerts in this browser</legend>
      {#each kinds as kind (kind)}
        <label><input type="checkbox" checked={preferences[kind]}
          onchange={event=>changePreference?.(kind,event.currentTarget.checked)}/> {deviceAlertLabels[kind]}</label>
      {/each}
    </fieldset>
    {#if changeSound}
      <fieldset>
        <legend>Alert sound in this browser</legend>
        <label><input type="checkbox" checked={preferences.sound}
          onchange={event=>changeSound(event.currentTarget.checked)}/> Play a sound for new visible alerts</label>
        <p>Sound plays only while Portfolio is open in the foreground.</p>
        {#if preferences.sound && !soundReady && enableSound}
          <button onclick={enableSound}>Enable sound in this tab</button>
        {/if}
        {#if preferences.sound && soundError}<p role="status">{soundError}</p>{/if}
      </fieldset>
    {/if}
  {/if}
  {#if preferencesError}<p role="status">{preferencesError}</p>{/if}
  {#if acknowledgmentError}<p role="alert">{acknowledgmentError}</p>{/if}
  {#if acknowledging}<p role="status">Acknowledging alert…</p>{/if}
  {#if unavailable}<p role="status">Could not refresh alerts.</p>{/if}
  {#if alerts.length}
    <ul>
      {#each alerts as alert (JSON.stringify([alert.id,alert.occurrence]))}
        <li>
          <div>
            <strong>{alert.title}</strong>
            <span>{alert.projectName ?? 'Profile'} · {alert.source==='timer'?'Countdown':alert.source==='profile'?'Reminder':alert.source==='milestone'?'Milestone':'List item'}</span>
            {#if alert.acknowledged}<span>Acknowledged</span>{/if}
          </div>
          {#if canOpen(alert)}<button disabled={busy || unavailable} onclick={()=>open(alert)}>{alert.source==='timer'?'Open countdown':alert.source==='profile'?'Open Reminders':'Open source'}</button>{/if}
          {#if acknowledge && alert.occurrence && !alert.acknowledged}
            <button aria-label={'Acknowledge '+alert.title+' for all browsers'} disabled={busy || unavailable || acknowledging}
              onclick={event=>acknowledgeRow(alert,event.currentTarget)}>Acknowledge for all browsers</button>
          {/if}
        </li>
      {/each}
    </ul>
  {:else if !unavailable}
    <p>{preferences ? 'No alerts to show.' : 'No alerts due.'}</p>
  {/if}
</dialog>

<style>
  .work-alerts {width:min(32rem,calc(100% - 2rem));max-height:calc(100% - 2rem);padding:1rem;border:1px solid var(--line);border-radius:.45rem;background:var(--paper);color:inherit}
  .work-alerts::backdrop {background:#24363135}
  h2 {margin-bottom:.6rem}
  ul {list-style:none;padding:0}
  fieldset {margin-top:.75rem}
  label {display:block}
  li {display:flex;flex-wrap:wrap;align-items:center;gap:.6rem;padding:.5rem 0;border-top:1px solid var(--line)}
  li div {flex:1 1 12rem;min-width:0;overflow-wrap:anywhere}
  li span {display:block;font-size:.875rem}
</style>
