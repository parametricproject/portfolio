<script lang="ts">
  // SPDX-License-Identifier: Apache-2.0
  import {onMount} from 'svelte'
  import {changeOwnerPassword,ownerConnectivity,ownerDiagnostics,ownerPolicy,primaryFence,saveOwnerPolicy,stageOwnerCertificate,
    type OwnerConnectivity,type OwnerPolicy} from './primary-client'
  import {certificateReplacementFailure,normalizeCertificateFingerprint,submittedCertificateFingerprint} from './certificate-replacement'
  import {RequestError} from './request-error'

  let {section,busy,expired,sessionEnded}:{
    section:string;busy:boolean;expired:()=>void;sessionEnded:(all:boolean)=>Promise<void>
  }=$props()
  let connectivity=$state<OwnerConnectivity>()
  let policy=$state<OwnerPolicy>()
  let diagnostic=$state('')
  let password=$state('')
  let currentPassword=$state('')
  let newPassword=$state('')
  let confirmation=$state('')
  let chain=$state('')
  let key=$state('')
  let pending=$state(false)
  let feedback=$state('')
  let certificateReadCurrent=$state(false)
  let replacement=$state<{kind:'saved'|ReturnType<typeof certificateReplacementFailure>;fingerprint?:string}>()
  let activeFingerprint=$derived(certificateReadCurrent?normalizeCertificateFingerprint(connectivity?.certificateFingerprint):undefined)
  let uncertainReplacement=$derived(replacement?.kind==='durability-uncertain' || replacement?.kind==='response-unconfirmed')
  let live=true
  const certificateErrors=new Map([
    ['certificate replacement: chain and private key must match','The certificate chain and private key must be valid PEM and match each other.'],
    ['certificate replacement: invalid or expired certificate chain','The certificate chain is invalid, expired, or not yet valid.'],
    ['certificate replacement: invalid certificate chain order or issuer','Check the order of the certificates and their issuers.'],
    ['certificate replacement: leaf certificate lacks TLS server usage','The leaf certificate must allow TLS server authentication.'],
    ['certificate replacement: certificate does not cover canonical hostname','The certificate must cover the configured browser hostname.'],
    ['certificate replacement: TLS directory must be privately writable','The host TLS directory must be privately writable. Check its permissions on the host.'],
  ])

  onMount(()=>{
    void refresh()
    return ()=>{live=false}
  })

  function failure(error:unknown,read:boolean){
    if(error instanceof RequestError){
      const certificateError=section==='Connectivity' && !read && error.status===400
        ?certificateErrors.get(error.message):undefined
      if(read && error.status===401){expired();return}
      if(error.status===401)feedback='Could not confirm the current password or session.'
      else if(error.status===429)feedback='Too many authentication attempts. Wait and try again.'
      else if(section==='Connectivity' && !read && error.status===503 && error.message==='certificate_not_published')
        feedback='The previously active certificate and key remain in use. Check the host certificate storage permissions and available space before trying again.'
      else if(certificateError)feedback=certificateError
      else if(error.status===400 || error.status===422)feedback='The host rejected the supplied values. Check the requirements and try again.'
      else if(section==='Connectivity' && !read)feedback='Check the protected connection and the supplied certificate details before trying again.'
      else feedback=read?'Could not read these Primary Instance settings.':'Could not confirm the change. Refresh these settings before trying again.'
    }else feedback=read?'Could not read these Primary Instance settings.':'Could not confirm the change. Refresh these settings before trying again.'
  }

  async function refresh(){
    if(pending)return
    pending=true
    feedback=''
    try{
      if(section==='Authentication'){
        const value=await ownerPolicy()
        if(live)policy=value
      }else if(section==='Connectivity'){
        const value=await ownerConnectivity()
        if(live){
          connectivity=value
          certificateReadCurrent=true
        }
      }else{
        const value=await ownerDiagnostics()
        if(live)diagnostic=diagnosticReport(value)
      }
    }catch(error){if(live){
      if(section==='Connectivity')certificateReadCurrent=false
      failure(error,true)
    }}
    finally{pending=false}
  }

  function diagnosticReport(value:unknown){
    if(!value || typeof value!=='object')throw new Error('Invalid diagnostics response.')
    const {format,distribution,https,sessionPersistence,registrySchema,profileSchema}=value as Record<string,unknown>
    if(format!==1 || distribution!=='primary-container' || typeof https!=='boolean' ||
      sessionPersistence!=='process-local' ||
      typeof registrySchema!=='number' || !Number.isSafeInteger(registrySchema) ||
      typeof profileSchema!=='number' || !Number.isSafeInteger(profileSchema))
      throw new Error('Invalid diagnostics response.')
    return JSON.stringify({format,distribution,https,sessionPersistence,registrySchema,profileSchema},null,2)
  }

  function download(){
    if(!diagnostic)return
    const url=URL.createObjectURL(new Blob([diagnostic+'\n'],{type:'application/json'}))
    const link=document.createElement('a')
    link.href=url
    link.download='portfolio-diagnostics.json'
    link.click()
    setTimeout(()=>URL.revokeObjectURL(url),1000)
  }

  async function update(job:()=>Promise<void>,success:string){
    if(pending || busy)return
    pending=true
    feedback=''
    try{
      await job()
      if(live)feedback=success
    }catch(error){if(live)failure(error,false)}
    finally{pending=false}
  }

  function applyPolicy(event:SubmitEvent){
    event.preventDefault()
    if(!policy || !password)return
    const current=password
    const values={...policy}
    password=''
    void update(()=>saveOwnerPolicy(current,values),'Session limits saved.')
  }

  function applyPassword(event:SubmitEvent){
    event.preventDefault()
    if([...newPassword].length<15 || new TextEncoder().encode(newPassword).length>1024){
      feedback='Use at least 15 characters and no more than 1,024 bytes for the new password.'
      return
    }
    if(newPassword!==confirmation){
      feedback='Enter the same new password in both fields.'
      return
    }
    const current=currentPassword
    const next=newPassword
    currentPassword='';newPassword='';confirmation=''
    void update(async()=>{
      await changeOwnerPassword(current,next)
      await sessionEnded(true)
    },'Owner password changed.')
  }

  async function applyCertificate(event:SubmitEvent){
    event.preventDefault()
    if(busy || pending || !connectivity?.https || !connectivity.replace || !password || !chain || !key)return
    if(uncertainReplacement && (!activeFingerprint || !replacement?.fingerprint))return
    const check=primaryFence()
    const values=[password,chain,key] as const
    password='';chain='';key=''
    pending=true
    feedback=''
    let sent=false
    let fingerprint:string|undefined
    try{
      fingerprint=await submittedCertificateFingerprint(values[1])
      if(!live)return
      check()
      if(uncertainReplacement && fingerprint!==replacement?.fingerprint){
        feedback='The retry must use the same leaf certificate shown below. Re-enter its original chain and matching private key.'
        return
      }
      certificateReadCurrent=false
      sent=true
      await stageOwnerCertificate(...values)
      if(live)replacement={kind:'saved',fingerprint}
    }catch(error){
      if(!live)return
      if(!sent){
        feedback='Your browser session changed before the certificate was submitted. Refresh to try again.'
        return
      }
      const kind=certificateReplacementFailure(error)
      if(kind==='rejected' && uncertainReplacement){
        // Rejection of the retry does not resolve the earlier attempt.
        failure(error,false)
        return
      }
      replacement={kind,fingerprint}
      if(kind==='rejected')failure(error,false)
    }finally{pending=false}
  }
</script>

{#if feedback}<p role="status">{feedback}</p>{/if}
{#if section==='Authentication'}
  {#if policy}
    <form onsubmit={applyPolicy}>
      <fieldset disabled={busy || pending}>
        <legend>Absolute session lifetimes</legend>
        <p>New limits apply to future sessions.</p>
        <label>LAN HTTP hours <input type="number" min="1" max="8" step="1" required bind:value={policy.httpHours}/></label>
        <label>Protected HTTPS hours <input type="number" min="1" max="168" step="1" required bind:value={policy.protectedHours}/></label>
        <label>Remembered HTTPS hours <input type="number" min="24" max="720" step="1" required bind:value={policy.rememberedHours}/></label>
        <label>Current owner password <input type="password" autocomplete="current-password" maxlength="1024" required bind:value={password}/></label>
        <button>Save session limits</button>
      </fieldset>
    </form>
  {/if}
  <form onsubmit={applyPassword}>
    <fieldset disabled={busy || pending}>
      <legend>Change owner password</legend>
      <p>Use at least 15 characters. Changing the password ends all owner sessions.</p>
      <label>Current owner password <input type="password" autocomplete="current-password" maxlength="1024" required bind:value={currentPassword}/></label>
      <label>New owner password <input type="password" autocomplete="new-password" maxlength="1024" required bind:value={newPassword}/></label>
      <label>Confirm new password <input type="password" autocomplete="new-password" maxlength="1024" required bind:value={confirmation}/></label>
      <button>Change owner password and sign out</button>
    </fieldset>
  </form>
{:else if section==='Connectivity'}
  {#if connectivity}
    <dl>
      <dt>Transport</dt><dd>{connectivity.https?'Protected HTTPS':'Unprotected LAN HTTP'}</dd>
      <dt>Configured browser address</dt><dd>{connectivity.origin}</dd>
      {#if certificateReadCurrent && connectivity.expires}<dt>Certificate expires</dt><dd>{new Date(connectivity.expires).toLocaleString()}</dd>{/if}
      {#if activeFingerprint}<dt>Active certificate SHA-256 fingerprint</dt><dd><code>{activeFingerprint}</code></dd>{/if}
    </dl>
    {#if !connectivity.https}
      <p>Devices on the local network may intercept HTTP credentials and content. Use a trusted connection.</p>
      <p>Set up the certificate and private key on the host, then activate HTTPS with a stopped host restart. Resolve drafts at this browser address first. Sessions and browser drafts stay scoped to their original address.</p>
    {/if}
    {#if replacement}
      <section aria-label="Certificate replacement result">
        <div role="status">
          {#if replacement.kind==='saved'}
            <p>The host confirmed that the certificate was activated and saved.</p>
          {:else if replacement.kind==='durability-uncertain'}
            <p>The host activated the new certificate. It could not confirm that the certificate will survive a restart.</p>
          {:else if replacement.kind==='response-unconfirmed'}
            <p>Portfolio did not receive a conclusive response. The host may have activated the submitted certificate.</p>
          {:else}
            <p>The host rejected the certificate replacement.</p>
          {/if}
        </div>
        {#if replacement.fingerprint}<p>Submitted leaf SHA-256 fingerprint <code>{replacement.fingerprint}</code></p>{/if}
        {#if replacement.kind!=='rejected'}
          {#if !certificateReadCurrent}
            <p>Refresh the active certificate to compare fingerprints.</p>
          {:else if !activeFingerprint || !replacement.fingerprint}
            <p>A fingerprint is unavailable for comparison. Verify the host's active certificate and storage before trying again.</p>
          {:else if activeFingerprint===replacement.fingerprint}
            <p>The active leaf matches the submitted fingerprint.</p>
          {:else}
            <p>The active leaf differs from the submitted fingerprint. Verify the host's active certificate before trying again.</p>
          {/if}
        {/if}
        {#if uncertainReplacement}
          <p>Keep the host running while you check its certificate storage. Correct any storage problem, then re-enter the same verified chain and matching private key with your current password.</p>
          {#if certificateReadCurrent}
            <button type="button" disabled={busy || pending} onclick={()=>{replacement=undefined;feedback=''}}>Start a different replacement</button>
          {/if}
        {/if}
      </section>
    {/if}
    {#if connectivity.https && connectivity.replace}
      <form onsubmit={applyCertificate}>
        <fieldset disabled={busy || pending || (uncertainReplacement && (!activeFingerprint || !replacement?.fingerprint))}>
          <legend>{uncertainReplacement?'Retry the same HTTPS certificate':'Replace the HTTPS certificate'}</legend>
          <label>PEM certificate chain <textarea autocomplete="off" spellcheck="false" maxlength="65536" required bind:value={chain}></textarea></label>
          <label>PEM private key <textarea autocomplete="off" spellcheck="false" maxlength="32768" required bind:value={key}></textarea></label>
          <label>Current owner password <input type="password" autocomplete="current-password" maxlength="1024" required bind:value={password}/></label>
          <button>{uncertainReplacement?'Retry certificate replacement':'Replace HTTPS certificate'}</button>
        </fieldset>
      </form>
    {/if}
  {/if}
{:else if diagnostic}
  <p>Review the diagnostic report before downloading it.</p>
  <pre>{diagnostic}</pre>
  <button onclick={download} disabled={busy || pending}>Download diagnostic report</button>
{/if}
<button disabled={busy || pending} onclick={refresh}>{pending?'Working…':section==='Connectivity' && connectivity?.https?'Refresh active certificate':'Refresh'}</button>

<style>
  fieldset {margin-bottom:.8rem}
  label {display:block;margin-block:.3rem}
  textarea {display:block;width:100%;min-height:4rem}
  dd,pre,code {white-space:pre-wrap;overflow-wrap:anywhere}
</style>
