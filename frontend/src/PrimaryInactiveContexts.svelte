<script lang="ts">
  // SPDX-License-Identifier: Apache-2.0
  import {onMount,tick} from 'svelte'
  import type {Profile} from './api'
  import {BrowserContextBusy,browserWorkLocks,forgetInactiveContext,formatBrowserDevice,previousWork,type PreviousWork} from './primary-client'
  import {discardPreviousWorkDrafts,previousWorkHasLocalDrafts} from './persistent-drafts'
  import {RequestError} from './request-error'

  type Entry=PreviousWork & {localDrafts:boolean;browserAvailable:boolean;current:boolean}
  let {profiles,busy,claim,sessionRequired,retiring=$bindable(false)}:{
    profiles:Profile[]
    busy:boolean
    claim:(work:PreviousWork)=>Promise<void>
    sessionRequired:()=>void
    retiring?:boolean
  }=$props()
  let contexts=$state<Entry[]>()
  let profileNames=$derived(new Map(profiles.map(profile=>[profile.id,profile.name])))
  let confirmation=$state<Entry>()
  let password=$state('')
  let loading=$state(false)
  let error=$state('')
  let notice=$state('')
  let refreshButton=$state<HTMLButtonElement>()
  let retireButton:HTMLButtonElement|undefined
  let passwordField=$state<HTMLInputElement>()
  let locked=$derived(busy || retiring)
  let live=true

  onMount(()=>{
    void refresh()
    const timer=setInterval(()=>{if(document.visibilityState!=='hidden')void refresh()},3000)
    const renew=()=>{if(document.visibilityState!=='hidden')void refresh()}
    window.addEventListener('focus',renew)
    document.addEventListener('visibilitychange',renew)
    return ()=>{
      live=false
      clearInterval(timer)
      window.removeEventListener('focus',renew)
      document.removeEventListener('visibilitychange',renew)
    }
  })

  async function refresh(){
    if(loading || locked || confirmation)return
    loading=true
    try{
      const [rows,locks]=await Promise.all([previousWork(),browserWorkLocks()])
      const visible=rows.filter(row=>profiles.some(profile=>profile.id===row.profileId))
      const listed=visible.map(row=>({
        ...row,localDrafts:previousWorkHasLocalDrafts(row),
        browserAvailable:row.available && !locks.busy.has(row.contextId),current:row.contextId===locks.own,
      }))
      if(!live)return
      contexts=listed
      error=''
    }catch(err){
      if(!live)return
      if(err instanceof RequestError && err.status===401)sessionRequired()
      else error='Could not refresh previous work. Portfolio will retry automatically.'
    }finally{loading=false}
  }

  async function reviewRetirement(work:Entry,button:HTMLButtonElement){
    if(locked || !work.browserAvailable || work.current)return
    retireButton=button
    confirmation=work
    error=''
    notice=''
    password=''
    await tick()
    passwordField?.focus()
  }

  async function cancelRetirement(){
    if(retiring)return
    confirmation=undefined
    password=''
    error=''
    await tick()
    if(retireButton?.isConnected)retireButton.focus()
    else refreshButton?.focus()
  }

  async function retire(event:SubmitEvent){
    event.preventDefault()
    if(locked || !confirmation || !password)return
    const work=confirmation
    const contextId=work.contextId
    const secret=password
    password=''
    error=''
    retiring=true
    try{
      const cleared=await forgetInactiveContext(contextId,secret,()=>discardPreviousWorkDrafts(work))
      if(!live)return
      contexts=contexts?.filter(context=>context.contextId!==contextId)
      confirmation=undefined
      notice=cleared?'Saved workspace discarded.':'Saved workspace discarded. Portfolio could not remove its local drafts from this browser.'
    }catch(err){
      if(!live)return
      if(err instanceof RequestError){
        if(err.message==='environment_conflict'){
          confirmation=undefined
          error='This workspace has an unpublished Project. Resume it to finish or discard the Project first.'
        }else if(err.status===401){
          error='Could not confirm the owner password or session. Re-enter the password or sign in again.'
        }else if(err.status===429){
          error='The host is limiting authentication attempts. Wait before trying again.'
        }else if(err.status===503 && err.message==='profile_maintenance'){
          error='The profile is temporarily unavailable for maintenance. Try again when the host is ready.'
        }else if([403,404,409].includes(err.status)){
          confirmation=undefined
          error='This workspace is no longer available to discard.'
        }
      }
      if(err instanceof BrowserContextBusy){
        confirmation=undefined
        error='This workspace is in use in another tab.'
      }
      if(!error)error='Could not discard this workspace. Check its current state before trying again.'
    }finally{
      retiring=false
      await tick()
      if(live)(confirmation?passwordField:refreshButton)?.focus()
    }
  }

  function activity(value:string|undefined){
    if(!value)return ''
    const date=new Date(value)
    return Number.isNaN(date.valueOf())?'':date.toLocaleString()
  }
</script>

<section aria-labelledby="previous-work-title">
  <h2 id="previous-work-title">Continue previous work</h2>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if confirmation}
    <form onsubmit={retire}>
      <p>Discard the saved workspace for {profileNames.get(confirmation.profileId) ?? 'this profile'}?</p>
      {#if confirmation.localDrafts}
        <p>This also discards unsaved drafts for this workspace in this browser.</p>
      {/if}
      <label>Current owner password
        <input bind:this={passwordField} bind:value={password} type="password" autocomplete="current-password" maxlength="1024" disabled={retiring} required/>
      </label>
      <button disabled={locked || !password}>Discard saved workspace</button>
      <button type="button" disabled={retiring} onclick={cancelRetirement}>Cancel</button>
    </form>
  {:else}
    {#if loading && !contexts}<p role="status">Finding previous work…</p>{/if}
    {#if contexts?.length}
      <ul>
        {#each contexts as work (work.contextId)}
          <li>
            <strong>{profileNames.get(work.profileId) ?? 'Profile'}</strong>
            <p>{[work.projectName,work.workspaceName,work.focusName].filter(Boolean).join(' › ') || 'System Menu'}</p>
            {#if work.deviceLabel || work.deviceDescription || activity(work.lastActivity)}
              <p class="activity">{[formatBrowserDevice(work.deviceLabel,work.deviceDescription),activity(work.lastActivity)].filter(Boolean).join(' · ')}</p>
            {/if}
            {#if work.localDrafts}<p>Unsaved drafts in this browser</p>{/if}
            {#if !work.browserAvailable}<p class="activity">Workspace in use. Availability updates automatically.</p>{/if}
            <div class="actions">
              <button disabled={locked || !work.browserAvailable} onclick={()=>claim(work)}>Resume</button>
              <button disabled={locked || !work.browserAvailable || work.current} onclick={event=>reviewRetirement(work,event.currentTarget)}>Discard…</button>
            </div>
          </li>
        {/each}
      </ul>
    {:else if contexts && !loading}
      <p>No saved workspaces.</p>
    {/if}
    {#if error}<button bind:this={refreshButton} disabled={locked || loading} onclick={refresh}>Try again</button>{/if}
  {/if}
</section>

<style>
  section {padding-block:.7rem;border-top:1px solid var(--line)}
  ul {list-style:none;padding:0;margin:.5rem 0}
  li {border-bottom:1px solid var(--line);padding:.55rem 0;overflow-wrap:anywhere}
  p {margin:.2rem 0}
  .activity {font-size:.875rem}
  .actions {display:flex;flex-wrap:wrap;gap:.35rem;margin-top:.3rem}
</style>
