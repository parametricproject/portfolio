<script lang="ts">
  // SPDX-License-Identifier: Apache-2.0
  import {onMount,tick} from 'svelte'
  import {coarseDeviceLabel,formatBrowserDevice,ownerSessions,renameOwnerDevice,revokeOwnerSession,type OwnerSession} from './primary-client'
  import {RequestError} from './request-error'

  let {busy,expired,sessionEnded}:{busy:boolean;expired:()=>void;sessionEnded:(all:boolean)=>Promise<void>}=$props()
  let sessions=$state<OwnerSession[]>([])
  let operation=$state<{all:boolean;id:string;current:boolean}>()
  let password=$state('')
  let field=$state<HTMLInputElement>()
  let refresh=$state<HTMLButtonElement>()
  let pending=$state(false)
  let editingDevice=$state(false)
  let deviceLabel=$state('')
  let deviceField=$state<HTMLInputElement>()
  let renameButton=$state<HTMLButtonElement>()
  let error=$state('')
  let notice=$state('')
  let live=true
  let invoker:HTMLButtonElement|undefined
  let currentSession=$derived(sessions.find(session=>session.current))

  onMount(()=>{
    void read()
    return ()=>{live=false}
  })

  async function read(){
    if(pending)return
    pending=true
    error=''
    try{
      const rows=await ownerSessions()
      if(live)sessions=rows
    }catch(err){
      if(live){
        sessions=[]
        if(err instanceof RequestError && err.status===401)expired()
        else error='Could not load sessions. Check the Primary Instance connection and try again.'
      }
    }finally{pending=false}
  }

  async function choose(button:HTMLButtonElement,session:OwnerSession|undefined=undefined){
    invoker=button
    operation={all:!session,id:session?.id ?? '',current:session?.current ?? false}
    password=''
    error=''
    notice=''
    await tick()
    field?.focus()
  }

  async function editDevice(){
    deviceLabel=currentSession?.deviceLabel || currentSession?.deviceDescription || coarseDeviceLabel()
    editingDevice=true
    error='';notice=''
    await tick()
    deviceField?.focus()
    deviceField?.select()
  }

  async function cancelDevice(){
    editingDevice=false
    await tick()
    renameButton?.focus()
  }

  async function saveDevice(event:SubmitEvent){
    event.preventDefault()
    const name=deviceLabel.trim()
    if(!name || pending || busy)return
    pending=true
    error='';notice=''
    try{
      await renameOwnerDevice(name)
      if(!live)return
      sessions=sessions.map(session=>session.current?{...session,deviceLabel:name}:session)
      notice='Device label saved.'
      editingDevice=false
    }catch(err){
      if(!live)return
      if(err instanceof RequestError && err.status===401)expired()
      else error='Could not save this device label. Try again.'
    }finally{pending=false}
    if(live && !editingDevice){
      await tick()
      renameButton?.focus()
    }
  }

  async function cancel(){
    operation=undefined
    password=''
    await tick()
    if(!live)return
    if(invoker?.isConnected)invoker.focus()
    else refresh?.focus()
  }

  async function submit(event:SubmitEvent){
    event.preventDefault()
    const choice=operation
    if(!choice || !password || pending || busy)return
    const secret=password
    password=''
    pending=true
    error=''
    try{
      await revokeOwnerSession(secret,choice.id,choice.all)
      if(!live)return
      if(choice.all || choice.current){
        operation=undefined
        await sessionEnded(choice.all)
        return
      }
      sessions=sessions.filter(session=>session.id!==choice.id)
      notice='Session ended.'
      void cancel()
    }catch(err){
      if(!live)return
      error=err instanceof RequestError && err.status===401
        ? 'Could not confirm the owner password or session. Enter the password again to retry.'
        : err instanceof RequestError && err.status===429
          ? 'The host is limiting authentication attempts. Wait and try again.'
          : 'Session revocation could not be confirmed. Refresh the session list before retrying.'
      void tick().then(()=>{if(live)field?.focus()})
    }finally{pending=false}
  }
</script>

<h3>Signed-in browsers</h3>
{#if error}<p role="alert">{error}</p>{/if}
{#if notice}<p role="status">{notice}</p>{/if}
{#if operation}
  <form onsubmit={submit}>
    <p>{operation.all?'Sign out every browser, including this one?':'Sign out the selected browser?'}</p>
    <label>Current owner password
      <input bind:this={field} bind:value={password} type="password" autocomplete="current-password" disabled={pending} required maxlength="1024"/>
    </label>
    <button disabled={busy || pending || !password}>{operation.all?'Sign out all browsers':'Sign out selected browser'}</button>
    <button type="button" data-cancel-editor disabled={pending} onclick={cancel}>Cancel</button>
  </form>
{:else}
  {#if currentSession}
    <p>This browser · {formatBrowserDevice(currentSession.deviceLabel,currentSession.deviceDescription || coarseDeviceLabel())}</p>
    {#if editingDevice}
      <form onsubmit={saveDevice}>
        <label>Device label <input bind:this={deviceField} bind:value={deviceLabel} maxlength="80" required disabled={busy || pending}/></label>
        <button disabled={busy || pending || !deviceLabel.trim()}>Save device label</button>
        <button type="button" disabled={busy || pending} onclick={cancelDevice}>Cancel</button>
      </form>
    {:else}
      <button bind:this={renameButton} disabled={busy || pending} onclick={editDevice}>Edit device label</button>
    {/if}
  {/if}
  <button bind:this={refresh} disabled={busy || pending || editingDevice} onclick={read}>Refresh browsers</button>
  <button disabled={busy || pending || editingDevice} onclick={event=>choose(event.currentTarget)}>Sign out all browsers…</button>
  {#if sessions.length}
    <ul>
      {#each sessions.filter(session=>!session.current) as session (session.id)}
        <li>
          <p>{formatBrowserDevice(session.deviceLabel,session.deviceDescription) || 'Another browser'}</p>
          <p>Signed in {new Date(session.created).toLocaleString()}. Expires {new Date(session.expires).toLocaleString()}.</p>
          <button disabled={busy || pending || editingDevice} onclick={event=>choose(event.currentTarget,session)}>Sign out this browser…</button>
        </li>
      {/each}
    </ul>
  {:else if !pending && !error}
    <p>No sessions reported.</p>
  {/if}
{/if}

<style>
  ul {padding-left:1rem}
  li {overflow-wrap:anywhere}
</style>
