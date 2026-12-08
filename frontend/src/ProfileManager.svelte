<script lang="ts">
  import {tick} from 'svelte'
  import {createProfile,deleteProfile,hasSession,RequestError,type Profile} from './api'
  let {profiles,active,busy,change,switchTo,primary=false}: {
    profiles:Profile[];active:string;busy:boolean;primary?:boolean
    change:(job:()=>Promise<unknown>,success:string,onError?:(error:unknown)=>boolean)=>Promise<void>
    switchTo:(id:string)=>Promise<void>
  }=$props()
  let name=$state('')
  let chosen=$state('')
  let target=$derived(profiles.find(p=>p.id===chosen))
  let confirmation=$state('')
  let password=$state('')
  let deleteError=$state('')
  let deletion=$state.raw<Profile>()
  let currentDeletion=$derived(!!deletion && deletion.id===target?.id &&
    deletion.generation===target.generation && deletion.revision===target.revision && deletion.name===target.name)
  let deleteButton=$state<HTMLButtonElement>()
  let confirmationInput=$state<HTMLInputElement>()
  let passwordInput=$state<HTMLInputElement>()
  let profilesInput=$state<HTMLSelectElement>()
  async function create(event:SubmitEvent) {
    event.preventDefault()
    await change(async()=>{const p=await createProfile(name);name='';chosen=p.id;resetDeletion()},'Profile created.')
  }

  function resetDeletion(){
    deletion=undefined
    confirmation=''
    password=''
    deleteError=''
  }

  async function confirmDeletion(){
    if(!target)return
    resetDeletion()
    deletion=target
    await tick()
    confirmationInput?.focus()
  }

  async function cancelDeletion(){
    resetDeletion()
    await tick()
    const control=deleteButton ?? profilesInput
    control?.focus()
  }

  async function remove(event:SubmitEvent){
    event.preventDefault()
    const profile=deletion
    if(busy || !currentDeletion || !profile || profile.id===active || confirmation!==profile.name || (primary && (!password || !profile.generation)))return
    const exactName=confirmation
    const secret=primary?password:undefined
    password=''
    deleteError=''
    await change(async()=>{
      await deleteProfile(profile,exactName,secret)
      chosen=''
      resetDeletion()
    },'Profile deleted.',deletionFailure)
    await tick()
    if(deletion && primary)passwordInput?.focus()
    else if(!deletion)profilesInput?.focus()
  }

  function deletionFailure(err:unknown){
    if(!primary || !(err instanceof RequestError))return false
    if(err.message==='environment_conflict')deleteError='This profile is open in a live tab context. Switch or end the sessions using it before deleting the profile.'
    else if(err.status===401 && hasSession())deleteError='Could not confirm the owner password or session. Re-enter the password to try again.'
    else if(err.status===429)deleteError='The host is limiting authentication attempts. Wait before trying again.'
    else return false
    return true
  }
</script>

<form data-recovery-passive data-recovery-draft={!!name || undefined} onsubmit={create}>
  <label for="new-profile">New profile name</label>
  <input id="new-profile" bind:value={name} disabled={busy || !!deletion} required/>
  <button disabled={busy || !!deletion || !name.trim()}>Create profile</button>
</form>
<label for="profiles">Profiles</label>
<select id="profiles" bind:this={profilesInput} bind:value={chosen} disabled={busy} onchange={resetDeletion}>
  <option value="">Select a profile</option>
  {#each profiles as p (p.id)}<option value={p.id} disabled={!p.revision}>{p.name || p.id+" (unavailable)"}{p.id===active?' (active)':''}</option>{/each}
</select>
{#if target}
  <p><code>{target.id}</code></p>
  {#if target.id!==active}
    {#if !primary}
      <button disabled={busy} onclick={()=>target && switchTo(target.id)}>Switch to profile</button>
    {/if}
    {#if !deletion}
      <button bind:this={deleteButton} disabled={busy || (primary && !target.generation)} onclick={confirmDeletion}>Delete profile…</button>
      {#if primary && !target.generation}<p>Profile version unavailable. Reopen this profile list before deleting it.</p>{/if}
      {#if !primary}<p>Switching opens a new session for the selected profile.</p>{/if}
    {/if}
  {:else}
    <p>Switch to another profile before deleting this one.</p>
  {/if}
{/if}
{#if deletion}
  <form onsubmit={remove}>
    {#if !currentDeletion}<p role="alert">The selected profile changed. Cancel and review it before deleting.</p>{/if}
    {#if deleteError}<p role="alert">{deleteError}</p>{/if}
    <label for="confirmation">To permanently delete this profile and its local data, type its name exactly.</label>
    <input id="confirmation" bind:this={confirmationInput} bind:value={confirmation} autocomplete="off" disabled={busy || !currentDeletion} required/>
    {#if primary}
      <label for="delete-profile-password">Current owner password</label>
      <input id="delete-profile-password" bind:this={passwordInput} bind:value={password} type="password"
        autocomplete="current-password" maxlength="1024" disabled={busy || !currentDeletion} required/>
    {/if}
    <button disabled={busy || !currentDeletion || confirmation!==deletion.name || (primary && (!password || !deletion.generation))}>Permanently delete</button>
    <button type="button" data-cancel-editor disabled={busy} onclick={cancelDeletion}>Cancel</button>
  </form>
{/if}
