<script lang="ts">
  // SPDX-License-Identifier: Apache-2.0
  import {tick} from 'svelte'
  import type {Profile} from './api'
  import type {PreviousWork} from './primary-client'
  import ApplicationInformation from './ApplicationInformation.svelte'
  import PrimaryInactiveContexts from './PrimaryInactiveContexts.svelte'

  let {profiles,busy,message,initializing=false,protectedTransport=true,setup,signIn,select,signOut,claim,sessionRequired,refreshProfiles,retiring=$bindable(false)}:{
    profiles:Profile[]|null
    busy:boolean
    message:string
    initializing?:boolean
    protectedTransport?:boolean
    setup?:(credential:string,password:string)=>Promise<void>
    signIn:(password:string,remember:boolean)=>Promise<void>
    select:(profileId:string)=>Promise<void>
    signOut:()=>Promise<void>
    claim:(work:PreviousWork)=>Promise<void>
    sessionRequired:()=>void
    refreshProfiles:()=>Promise<void>
    retiring?:boolean
  }=$props()
  let password=$state('')
  let credential=$state('')
  let confirmation=$state('')
  let remember=$state(false)
  let setupError=$state('')
  let selected=$state('')
  let field=$state<HTMLInputElement>()
  let chooser=$state<HTMLSelectElement>()
  let refreshButton=$state<HTMLButtonElement>()
  let heading=$state<HTMLHeadingElement>()
  let choosingLocked=$derived(busy || retiring)
  let choice=$derived(profiles?.some(profile=>profile.id===selected) ? selected : profiles?.[0]?.id ?? '')

  export function focusAccess(){
    if(profiles)(heading ?? chooser ?? refreshButton)?.focus()
    else field?.focus()
  }

  async function submit(event:SubmitEvent){
    event.preventDefault()
    if(busy || !password)return
    const value=password
    password=''
    await signIn(value,protectedTransport && remember)
    await tick()
    focusAccess()
  }

  async function submitSetup(event:SubmitEvent){
    event.preventDefault()
    if(busy || !setup || !credential || !password)return
    if([...password].length<15 || new TextEncoder().encode(password).length>1024){
      setupError='Use at least 15 characters and no more than 1,024 bytes for the owner password.'
      return
    }
    if(password!==confirmation){
      setupError='Enter the same password in both fields.'
      return
    }
    const parameters=[credential,password] as const
    credential='';password='';confirmation='';setupError=''
    await setup(...parameters)
    await tick()
    focusAccess()
  }
</script>

<p class="brand">Portfolio</p>
{#if profiles}
  <h1 bind:this={heading} tabindex="-1">Choose where to work</h1>
  <PrimaryInactiveContexts {profiles} {busy} {claim} {sessionRequired} bind:retiring/>
  {#if profiles.length}
    <h2>Start fresh</h2>
    {#if profiles.length>1}
      <label>Profile
        <select bind:this={chooser} value={choice} disabled={choosingLocked} onchange={event=>selected=event.currentTarget.value}>
          {#each profiles as profile (profile.id)}
            <option value={profile.id}>{profile.name}</option>
          {/each}
        </select>
      </label>
    {:else}
      <p>{profiles[0].name}</p>
    {/if}
    <div class="access-actions">
      <button class="primary" disabled={choosingLocked || !choice} onclick={()=>select(choice)}>Start new workspace</button>
    </div>
  {:else}
    <p>No profiles are currently available.</p>
    <button bind:this={refreshButton} disabled={choosingLocked} onclick={refreshProfiles}>Refresh profiles</button>
  {/if}
  <button disabled={choosingLocked} onclick={signOut}>Sign out here</button>
{:else if initializing && setup}
  <h1>Set up Primary Instance</h1>
  {#if !protectedTransport}<p>LAN HTTP is unprotected. Other devices on the network may intercept credentials and content. Use a trusted connection.</p>{/if}
  <p>Choose an owner password with at least 15 characters.</p>
  <form onsubmit={submitSetup}>
    <label>Setup credential
      <input bind:this={field} bind:value={credential} type="password" autocomplete="off" maxlength="1024" disabled={busy} required/>
    </label>
    <label>Owner password
      <input bind:value={password} type="password" autocomplete="new-password" maxlength="1024" disabled={busy} required/>
    </label>
    <label>Confirm owner password
      <input bind:value={confirmation} type="password" autocomplete="new-password" maxlength="1024" disabled={busy} required/>
    </label>
    {#if setupError}<p role="alert">{setupError}</p>{/if}
    <button class="primary" disabled={busy}>Set owner password</button>
  </form>
{:else}
  <h1>Sign in to Primary Instance</h1>
  {#if !protectedTransport}<p>LAN HTTP is unprotected. Other devices on the network may intercept credentials and content. Use a trusted connection.</p>{/if}
  <form onsubmit={submit}>
    <label>Owner password
      <input bind:this={field} bind:value={password} type="password" maxlength="1024" autocomplete="current-password" disabled={busy} required/>
    </label>
    {#if protectedTransport}
      <label class="remember"><input type="checkbox" bind:checked={remember} disabled={busy}/> <span>Remember this browser</span></label>
    {/if}
    <button class="primary" disabled={busy || !password}>Sign in</button>
  </form>
{/if}
{#if message}<p role="status">{message}</p>{/if}
<ApplicationInformation/>

<style>
  label,select {display:block}
  select {min-width:0;max-width:100%;font:inherit}
  .access-actions {display:flex;flex-wrap:wrap;gap:.5rem;margin-block:.6rem}
  .remember {display:flex;align-items:center;gap:.55rem;min-height:2.25rem;width:fit-content;max-width:100%;cursor:pointer}
  .remember input {flex:none;width:1rem;height:1rem;margin:0;accent-color:var(--accent)}
</style>
