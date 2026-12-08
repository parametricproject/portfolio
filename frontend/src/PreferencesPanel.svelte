<script lang="ts">
  import {untrack} from 'svelte'
  import {savePreferences,type Settings} from './api'
  let {settings,option,busy,change}: {
    settings:Settings;option:string;busy:boolean
    change:(job:()=>Promise<unknown>,success:string)=>Promise<void>
  }=$props()
  const labels:Record<string,string>={ArrowLeft:'Left',ArrowRight:'Right',ArrowUp:'Up',ArrowDown:'Down',Enter:'Activate',Escape:'Back','/':'Switch overlay'}
  // The parent keys this editor by preference revision and active profile.
  let draft=$state<Record<string,string>>({})
  let keys=$derived({...settings.preferences.bindings,...draft})
  let notificationTime=$state(untrack(()=>settings.preferences.notificationTime ?? '09:00'))
  function saveTime(event:SubmitEvent){
    event.preventDefault()
    if(busy || !/^([01]\d|2[0-3]):[0-5]\d$/.test(notificationTime))return
    void change(()=>savePreferences({...settings.preferences,notificationTime}),'Notification time saved.')
  }
  let conflict=$derived(new Set(Object.values(keys)).size!==Object.keys(keys).length)
  function persist(bindings:Record<string,string>,showOverlayHints:boolean){
    return change(()=>savePreferences({...settings.preferences,bindings,showOverlayHints}),'Preferences saved.')
  }
</script>

{#if option==='Keyboard'}
  <form data-recovery-passive data-recovery-draft={Object.entries(draft).some(([key,value])=>value!==settings.preferences.bindings[key]) || undefined}
    onsubmit={(e)=>{e.preventDefault();if(!conflict)void persist(keys,settings.preferences.showOverlayHints)}}>
    {#each Object.entries(labels) as [action,label]}
      <label>{label}
        <select value={keys[action]} onchange={(e)=>draft[action]=e.currentTarget.value}>
          {#each [settings.defaults[action],...'abcdefghijklmnopqrstuvwxyz'] as key}
            <option value={key}>{key}</option>
          {/each}
        </select>
      </label>
    {/each}
    {#if conflict}<p role="alert">Two actions use the same key. Choose a distinct key for each.</p>{/if}
    <button disabled={busy || conflict}>Save bindings</button>
    <button type="button" disabled={busy} onclick={()=>persist(settings.defaults,settings.preferences.showOverlayHints)}>Restore default bindings</button>
  </form>
{:else if option==='Notifications'}
  <form data-recovery-passive data-recovery-draft={notificationTime!==(settings.preferences.notificationTime ?? '09:00') || undefined} onsubmit={saveTime}>
    <label>Default local notification time <input type="time" required bind:value={notificationTime}/></label>
    <p>Date-only profile reminders and Project alerts use this time in the current local time zone. Existing timed reminders keep their saved times.</p>
    <button disabled={busy || !notificationTime}>Save notification time</button>
  </form>
{:else}
  <label><input type="checkbox" checked={settings.preferences.showOverlayHints} disabled={busy}
    onchange={(e)=>{
      const value=e.currentTarget.checked
      e.currentTarget.checked=settings.preferences.showOverlayHints
      void persist(settings.preferences.bindings,value)
    }}/> Show shortcut hints in the Persistent Overlay</label>
{/if}
