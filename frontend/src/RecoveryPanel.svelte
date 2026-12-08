<script lang="ts">
  import {onDestroy,onMount,tick} from 'svelte'
  import {mediaV1,RequestError} from './api'
  import {isPrimary} from './primary-client'
  import {requestBackupDownload,submitBackupDownload,streamBackup,inspectBackup,restoreBackup,rollbackInfo,rollbackBackup,readRecoveryStatus} from './recovery-api'
  import {backupName,confirmedRecovery,recoveryCommand,recoveryError,recoveryOutcomes,writeBackupStream} from './recovery-ui'
  import {backupCapacity,mediaBytes} from './managed-media'

  type Preview=NonNullable<Awaited<ReturnType<typeof inspectBackup>>>
  type SavePicker=(options:{suggestedName:string;types:Array<{description:string;accept:Record<string,string[]>}>})=>Promise<{
    name:string;createWritable:()=>Promise<WritableStream<Uint8Array>>
  }>
  let {canRestore,busy,expired,prepareRecovery,onSessionEnding}:{canRestore:boolean;busy:boolean;expired:()=>void;
    prepareRecovery:()=>boolean;onSessionEnding:(ending:boolean)=>void}=$props()
  let file=$state<File>()
  const primary=isPrimary()
  let review=$state<{type:'restore'|'rollback';profile:Preview}>()
  let confirmation=$state('')
  let password=$state('')
  let working=$state(''),error=$state(''),notice=$state('')
  let received=$state(0)
  let lastRecovery=$state<Awaited<ReturnType<typeof readRecoveryStatus>>>(null)
  let statusUnavailable=$state(false)
  let capacity=$state<Awaited<ReturnType<typeof mediaV1.capacity>>>()
  let capacityUnavailable=$state(false)
  let capacityRequest=0
  let complete=$state(false)
  let replacing=false
  let live=true
  let pendingDownload:Window|null=null
  let reviewTitle=$state<HTMLElement>()
  let result=$state<HTMLElement>()
  let inspectButton=$state<HTMLButtonElement>(),rollbackButton=$state<HTMLButtonElement>()
  let locked=$derived(busy || !!working || complete)
  onMount(()=>{
    void loadStatus();void loadCapacity()
    window.addEventListener('portfolio-sources-changed',loadCapacity)
    return ()=>window.removeEventListener('portfolio-sources-changed',loadCapacity)
  })
  onDestroy(()=>{
    live=false
    closePendingDownload()
  })

  export function canLeave(){return !working && !complete}
  export function cancelReview(){
    if(locked || !review)return false
    const type=review.type
    review=undefined;confirmation='';password='';error=''
    void tick().then(()=>{if(live)(type==='restore'?inspectButton:rollbackButton)?.focus()})
    return true
  }

  function begin(message:string){working=message;error='';notice='';received=0}
  function failed(err:unknown,operation:string){
    if(!live)return
    error=recoveryError(err,operation)
    if(err instanceof RequestError && err.status===401)expired()
  }

  async function loadStatus(){
    statusUnavailable=false
    try{
      const outcome=await readRecoveryStatus()
      if(live)lastRecovery=outcome
    }catch(err){
      if(!live || replacing)return
      if(err instanceof RequestError && err.status===401)expired()
      else statusUnavailable=true
    }
  }

  async function loadCapacity(){
    if(replacing)return
    const request=++capacityRequest
    capacityUnavailable=false
    try{
      const usage=await mediaV1.capacity()
      if(live && capacityRequest===request)capacity=usage
    }catch(err){
      if(!live || replacing || capacityRequest!==request)return
      capacity=undefined
      if(err instanceof RequestError && err.status===401)expired()
      else capacityUnavailable=true
    }
  }

  async function requireRelaunch(message:string){
    complete=true;review=undefined;confirmation='';password='';file=undefined
    notice=message
    await tick()
    result?.focus()
  }

  async function saveBackup(){
    if(locked || review)return
    const picker=(window as Window & {showSaveFilePicker?:SavePicker}).showSaveFilePicker
    if(!picker)return
    begin('Choose a backup destination…')
    try{
      const destination=await picker.call(window,{suggestedName:backupName(),
        types:[{description:'Portfolio backup',accept:{'application/zip':['.zip']}}]})
      if(!live)return
      working='Preparing backup…'
      const body=await streamBackup()
      if(!live){await body.cancel();return}
      let output:WritableStream<Uint8Array>
      try{output=await destination.createWritable()}
      catch(err){await body.cancel().catch(()=>{});throw err}
      if(!live){
        await Promise.allSettled([body.cancel(),output.abort()])
        return
      }
      working='Writing backup…'
      await writeBackupStream(body,output,bytes=>{received=bytes})
      notice='Backup saved as '+destination.name+'. Inspect it in Backup and recovery before relying on it.'
    }catch(err){
      if(!(err instanceof DOMException && err.name==='AbortError' && working==='Choose a backup destination…'))failed(err,'save the backup')
    }finally{working=''}
  }

  function closePendingDownload(){
    const target=pendingDownload
    pendingDownload=null
    try{
      if(target && !target.closed && target.location.href==='about:blank')target.close()
    }catch{
      // The user navigated the window away from the blank download handoff.
    }
  }

  async function downloadBackup(){
    if(locked || review)return
    begin('Requesting a backup download…')
    try{
      const target=window.open('','_blank')
      if(!target){
        error='Allow Portfolio to open a download window, then try again.'
        return
      }
      pendingDownload=target
      target.opener=null
      target.document.title='Portfolio backup'
      target.document.body.textContent='Requesting a Portfolio backup. Check browser Downloads after the request is sent.'
      const ticket=await requestBackupDownload()
      if(!live)return
      if(!submitBackupDownload(target,window.location.origin,ticket)){
        error='The download window closed or changed. Choose Download backup to try again.'
        return
      }
      pendingDownload=null
      notice='Download requested. Check browser Downloads for completion, then inspect the archive before relying on it.'
    }catch(err){failed(err,'request the backup download')}
    finally{
      closePendingDownload()
      working=''
    }
  }

  async function inspect(type:'restore'|'rollback'){
    const selected=file
    if(locked || review || !canRestore || (type==='restore' && !selected))return
    begin(type==='restore'?'Validating backup…':'Checking the retained generation…')
    try{
      const profile=type==='restore' && selected ? await inspectBackup(selected) : await rollbackInfo()
      if(!live)return
      if(profile){
        review={type,profile};confirmation='';password=''
        await tick()
        reviewTitle?.focus()
      }else notice='No rollback generation is available.'
    }catch(err){failed(err,'inspect recovery data')}
    finally{working=''}
  }

  async function recover(event:SubmitEvent){
    event.preventDefault()
    const target=review
    if(locked || !canRestore || !target)return
    const command=recoveryCommand(target,confirmation)
    if(!command || (primary && !password))return
    const rollback=command.type==='rollback'
    if(!prepareRecovery()){
      error='Finish or cancel your open editor before restoring or rolling back.'
      return
    }
    begin(rollback?'Rolling back profile…':'Restoring profile…')
    const ownerPassword=primary?password:undefined
    password=''
    replacing=true
    onSessionEnding(true)
    let rereview=false
    try{
      if(rollback)await rollbackBackup(command.ticket,command.confirmation,ownerPassword)
      else await restoreBackup(command.ticket,command.confirmation,ownerPassword)
      if(!live)return
      if(primary){
        review=undefined;confirmation='';file=undefined
        notice='Recovery completed.'
        replacing=false
        onSessionEnding(false)
        window.dispatchEvent(new Event('portfolio-primary-recovered'))
      }else await requireRelaunch('Recovery completed. Relaunch Portfolio to open a new session.')
    }catch(err){
      if(err instanceof RequestError && err.message==='restart_for_recovery'){
        if(live)await requireRelaunch('Relaunch Portfolio to finish recovery. Check the result in Data Management after signing in.')
        return
      }
      replacing=false
      onSessionEnding(false)
      if(primary && err instanceof RequestError && err.status===401 && err.message==='authentication_required'){
        error='Could not confirm the owner password or session. Re-enter the password, or sign in again if the session ended.'
        return
      }
      rereview=err instanceof RequestError && [404,409,410].includes(err.status)
      if(rereview){review=undefined;confirmation=''}
      failed(err,rollback?'roll back the profile':'restore the profile')
    }finally{
      working=''
      if(rereview && live){
        await tick()
        const control=rollback?rollbackButton:inspectButton
        control?.focus()
      }
    }
  }
</script>

<section aria-labelledby="recovery-title">
  <h3 id="recovery-title">Backup and recovery</h3>
  {#if !complete && lastRecovery}
    <p>Last recovery result. {recoveryOutcomes[lastRecovery.outcome]}
      <time datetime={lastRecovery.at}>{new Date(lastRecovery.at).toLocaleString()}</time>
    </p>
  {:else if !complete && statusUnavailable}
    <p role="status">Could not check the last recovery result.</p>
    <button disabled={locked} onclick={loadStatus}>Retry result check</button>
  {/if}
  {#if working}<p role="status">{working}</p>{/if}
  {#if working && received}<p>{received.toLocaleString()} bytes received</p>{/if}
  {#if notice}<p role="status" tabindex="-1" bind:this={result}>{notice}</p>{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if !complete && !review}
    <p>A backup contains unencrypted personal data and the last committed changes. Unsaved drafts stay in your editor.</p>
    {#if capacity}
      {@const budget=backupCapacity(capacity)}
      <p>Estimated backup use for the database and managed files is {mediaBytes(capacity.used)} of {mediaBytes(capacity.limit)}.</p>
      <p>Estimated remaining capacity is {mediaBytes(budget.remaining)} before the manifest.</p>
      {#if budget.warning}<p role="status">{budget.warning}</p>{/if}
    {:else if capacityUnavailable}
      <p role="status">Could not check backup capacity.</p>
      <button disabled={locked} onclick={loadCapacity}>Retry capacity check</button>
    {/if}
    {#if typeof window!=='undefined' && 'showSaveFilePicker' in window}
      <button disabled={locked} onclick={saveBackup}>Choose backup destination…</button>
    {/if}
    <button disabled={locked} onclick={downloadBackup}>Download backup</button>
    <p>Downloads use your browser’s download settings.</p>
    {#if canRestore}
      <label>Backup archive <input type="file" accept=".zip,application/zip" disabled={locked}
        onchange={event=>{file=event.currentTarget.files?.[0];error='';notice=''}}/></label>
      {#if file}<p>Selected archive: {file.name}</p>{/if}
      <button bind:this={inspectButton} disabled={locked || !file} onclick={()=>inspect('restore')}>Review backup…</button>
      <button bind:this={rollbackButton} disabled={locked} onclick={()=>inspect('rollback')}>Review rollback…</button>
    {:else}
      <p>Restore and rollback are available from the System Menu.</p>
    {/if}
  {:else if review}
    <form onsubmit={recover}>
      <h4 tabindex="-1" bind:this={reviewTitle}>{review.type==='rollback'?'Review rollback':'Review restore'}</h4>
      <dl>
        <dt>Profile</dt><dd>{review.profile.name}</dd>
        <dt>Profile ID</dt><dd>{review.profile.profileId}</dd>
        <dt>Archive size</dt><dd>{review.profile.bytes.toLocaleString()} bytes</dd>
        <dt>Schema version</dt><dd>{review.profile.schema}</dd>
      </dl>
      {#if review.type==='rollback'}
        <p>Replace the installed profile with its retained generation.</p>
      {:else if review.profile.installed}
        <p>Replace the installed profile. This replacement becomes the latest rollback point.</p>
      {:else}
        <p>Install this backup as a separate profile.</p>
      {/if}
      {#if primary}
        <p>Recovery can replace a profile generation. Review unapplied changes in your other tabs before confirming.</p>
        <label>Current owner password
          <input type="password" autocomplete="current-password" bind:value={password} disabled={locked} required maxlength="1024"/>
        </label>
      {:else}
        <p>Recovery ends the session in every tab. Save or cancel unapplied edits in your other Portfolio tabs before confirming.</p>
      {/if}
      <p>Portfolio keeps matching reminder delivery records from this installation. Reminders delivered on another installation after this copy was made may alert again.</p>
      {#if review.profile.installed || review.type==='rollback'}
        <label>Type “{review.profile.name}” to confirm <input type="text" bind:value={confirmation} disabled={locked}/></label>
      {/if}
      <button disabled={locked || !canRestore || (primary && !password) || !confirmedRecovery(review.profile,review.type==='rollback',confirmation)}>
        {review.type==='rollback'?'Roll back profile':review.profile.installed?'Replace profile':'Restore profile'}
      </button>
      <button type="button" disabled={locked} onclick={cancelReview}>Cancel</button>
    </form>
  {/if}
</section>

<style>
  label {display:block;margin:.65rem 0;overflow-wrap:anywhere}
  input {display:block;max-width:100%;font:inherit}
  dl {display:grid;grid-template-columns:max-content minmax(0,1fr);gap:.35rem .65rem}
  dd {margin:0;overflow-wrap:anywhere}
  button {margin-right:.4rem}
</style>
