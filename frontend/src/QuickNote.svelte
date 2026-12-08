<script lang="ts">
  import {onMount,tick,untrack} from 'svelte'
  import {RequestError,type ClientContext,type DirectoryTree} from './api'
  import {commitQuickNote,refreshQuickNote} from './quick-note'
  import {directoryIndex} from './directories'
  import {createPersistentDraftStorage} from './persistent-drafts'
  import {isQuickNoteContext,readQuickNoteDraft,removeQuickNoteDraft,reviewQuickNoteDraft,writeQuickNoteDraft,
    type StoredQuickNote} from './quick-note-draft'

  let {notes,defaultDestination,busy,saveNote,saveDefault,refreshNotes,expired,finish,readContext}:{
    notes:DirectoryTree
    defaultDestination:string
    busy:boolean
    saveNote:(destination:string,body:string,revision:number)=>Promise<unknown>
    saveDefault:(destination:string)=>Promise<unknown>
    refreshNotes:()=>Promise<void>
    expired:()=>void
    finish:()=>void
    readContext?:()=>Promise<ClientContext>
  }=$props()

  let dialog:HTMLDialogElement
  let editor=$state<HTMLTextAreaElement>()
  let picker=$state<HTMLSelectElement>()
  let keep=$state<HTMLButtonElement>()
  let destination=$state(untrack(()=>defaultDestination))
  let body=$state('')
  let confirming=$state(false)
  let pending=$state(false)
  let error=$state('')
  let draftError=$state('')
  let draftStatus=$state('')
  let candidate=$state<StoredQuickNote>()
  let owner=$state<ClientContext>()
  let persisted:StoredQuickNote|undefined
  let baseRevision:number|undefined
  let uncertain=false
  let checking=$state(false)
  let recoverButton=$state<HTMLButtonElement>()
  let live=true
  let refreshPending=$state<''|'note'|'note-saved'|'default'>('')
  let index=$derived(directoryIndex(notes))
  let folders=$derived([...index.nodes.values()].map(node=>node.record).filter(record=>record.kind==='directory'))
  let valid=$derived(index.nodes.get(destination)?.record.kind==='directory')
  let locked=$derived(busy || pending)
  let needsReview=$derived(candidate && owner
    ? reviewQuickNoteDraft(candidate,owner,notes.revision,index.nodes.get(candidate.destination)?.record.kind==='directory')==='review'
    : false)

  function directoryPath(id:string){
    const labels:string[]=[]
    for(let node=index.nodes.get(id);node;node=index.nodes.get(node.record.parent))labels.unshift(node.record.label)
    return labels.join(' › ')
  }

  onMount(()=>{
    dialog.showModal()
    if(readContext)void locateDraft()
    else focusForm()
    return ()=>{live=false}
  })

  function focusForm(){
    if(valid)editor?.focus()
    else picker?.focus()
  }

  async function currentContext(){
    const current=await readContext?.()
    if(!isQuickNoteContext(current))throw new Error('Quick Note context unavailable')
    return {contextId:current.contextId,profileId:current.profileId,generation:current.generation}
  }

  async function locateDraft(){
    checking=true
    try{
      owner=await currentContext()
      if(!live)return
      const storage=createPersistentDraftStorage(owner,'quick-note')
      persisted=readQuickNoteDraft(storage,owner)
      if(!persisted && storage!==window.sessionStorage){
        const legacy=readQuickNoteDraft(window.sessionStorage,owner)
        if(legacy){
          writeQuickNoteDraft(storage,legacy)
          removeQuickNoteDraft(window.sessionStorage,legacy)
          persisted=legacy
        }
      }
      candidate=persisted
    }catch(err){
      if(!live)return
      if(err instanceof RequestError && err.status===401)expired()
      else draftError='Draft recovery is unavailable. You can still compose and save a note.'
    }finally{
      checking=false
      await tick()
      if(live){
        if(candidate)recoverButton?.focus()
        else focusForm()
      }
    }
  }

  function forgetDraft(){
    if(!persisted)return true
    try{
      if(!owner)throw new Error('Draft ownership is unavailable.')
      removeQuickNoteDraft(createPersistentDraftStorage(owner,'quick-note'),persisted)
      persisted=undefined
      return true
    }catch{
      draftError='The saved draft could not be removed from this browser.'
      return false
    }
  }

  function persistDraft(){
    if(!owner)return
    if(!body){forgetDraft();baseRevision=undefined;return}
    baseRevision??=notes.revision
    const next:StoredQuickNote={...owner,version:1,kind:'quick-note',destination,body,baseRevision,uncertain}
    try{
      writeQuickNoteDraft(createPersistentDraftStorage(owner,'quick-note'),next)
      persisted=next
      draftError=''
    }catch{
      draftError='This browser could not store the draft. Your current input is still available in this tab.'
    }
  }

  async function resolveDraft(action:(saved:StoredQuickNote,current:ClientContext)=>void){
    const saved=candidate
    if(!saved || locked || checking)return
    checking=true
    try{
      const current=await currentContext()
      if(!live)return
      if(saved.contextId!==current.contextId || saved.profileId!==current.profileId){
        candidate=undefined
        persisted=undefined
        owner=undefined
        draftError='The profile or browser context changed. Reopen Quick Note to check for a draft.'
        return
      }
      owner=current
      action(saved,current)
    }catch(err){
      if(!live)return
      if(err instanceof RequestError && err.status===401)expired()
      else draftError='Could not verify the current profile and tab. The saved draft is still available.'
    }finally{
      checking=false
      await tick()
      if(live){
        if(candidate)recoverButton?.focus()
        else focusForm()
      }
    }
  }

  function recover(){
    return resolveDraft((saved,current)=>{
      const review=reviewQuickNoteDraft(saved,current,notes.revision,index.nodes.get(saved.destination)?.record.kind==='directory')
      body=saved.body
      destination=review==='review'?'':saved.destination
      baseRevision=review==='review'?notes.revision:saved.baseRevision
      uncertain=saved.uncertain
      candidate=undefined
      const notices=[]
      if(review==='review')notices.push('Review the recovered note and choose a current destination before saving.')
      if(uncertain)notices.push('Check Notes before saving. An earlier attempt may already have created this note.')
      draftStatus=notices.join(' ')
      persistDraft()
    })
  }

  function discardSaved(){
    return resolveDraft(()=>{
      if(forgetDraft()){candidate=undefined;draftError=''}
    })
  }

  async function cancel(){
    if(locked)return
    if(candidate || checking){finish();return}
    if(!body){if(forgetDraft())finish();return}
    confirming=true
    await tick()
    keep?.focus()
  }

  function discardNote(){
    if(forgetDraft())finish()
  }

  async function keepEditing(){
    confirming=false
    await tick()
    editor?.focus()
  }

  function protectKeys(event:KeyboardEvent){
    event.stopPropagation()
    if(event.key!=='Escape' || event.isComposing || event.ctrlKey || event.metaKey || event.altKey)return
    event.preventDefault()
    if(!event.repeat)void (confirming ? keepEditing() : cancel())
  }

  async function retryRefresh(){
    if(locked)return
    pending=true
    const committed=refreshPending
    if(await refreshQuickNote(refreshNotes,expired)){
      refreshPending=''
      if(committed==='note'){
        if(forgetDraft())finish()
        else refreshPending='note-saved'
      }
    }
    pending=false
  }

  async function write(kind:'note'|'default',commit:()=>Promise<unknown>){
    pending=true
    error=''
    try{
      const result=await commitQuickNote(commit,refreshNotes,expired,()=>{
        if(kind==='note' && !forgetDraft())draftStatus='The note was saved but its browser draft could not be removed.'
      })
      switch(result){
        case 'saved':
        case 'refresh-needed':
          if(kind==='note')body=''
          if(result==='refresh-needed')refreshPending=kind
          else if(kind==='note' && !draftStatus)finish()
          else if(kind==='note')refreshPending='note-saved'
          break
        case 'conflict':
        case 'invalid':
          if(kind==='note'){uncertain=false;persistDraft()}
          error=result==='conflict'?'Notes changed. Check the destination and retry.':'Check the destination and note before retrying.'
          break
        case 'failed': error=kind==='note'?'Save outcome unknown. Check Notes before retrying. Your draft is still here.':'Could not update the default destination.';break
      }
    }finally{pending=false}
  }

  function submit(event:SubmitEvent){
    event.preventDefault()
    if(locked || checking || refreshPending || !valid || !body.trim())return
    draftStatus=''
    uncertain=true
    persistDraft()
    void write('note',()=>saveNote(destination,body,notes.revision))
  }

  function setDefault(next:string){
    if(locked || refreshPending || (next && !valid))return
    void write('default',()=>saveDefault(next))
  }
</script>

<dialog class="quick-note" aria-labelledby="quick-note-title" bind:this={dialog}
  onkeydown={protectKeys} oncancel={event=>{event.preventDefault();void cancel()}}>
  <h2 id="quick-note-title">Quick Note</h2>
  {#if draftError}<p role="alert">{draftError}</p>{/if}
  {#if checking}
    <p role="status">Checking for a saved draft…</p>
    <button disabled={locked} onclick={cancel}>Close</button>
  {:else if candidate}
    <p>A Quick Note draft is saved in this browser for this context.</p>
    {#if needsReview}<p>Notes or the profile generation changed. Review the note and choose a current destination after recovery.</p>{/if}
    {#if candidate.uncertain}<p>An earlier save may have created this note. Check Notes before saving again.</p>{/if}
    <div class="quick-note-actions">
      <button bind:this={recoverButton} disabled={locked} onclick={recover}>Recover draft</button>
      <button disabled={locked} onclick={discardSaved}>Discard saved draft</button>
      <button disabled={locked} onclick={cancel}>Close</button>
    </div>
  {:else if confirming}
    <p>Discard this unsaved note?</p>
    <div class="quick-note-actions">
      <button bind:this={keep} onclick={keepEditing}>Keep editing</button>
      <button onclick={discardNote}>Discard note</button>
    </div>
  {:else if refreshPending==='note' || refreshPending==='note-saved'}
    <p role="status">{refreshPending==='note'?'Note saved. Could not refresh Notes.':'Note saved.'}</p>
    <div class="quick-note-actions">
      {#if refreshPending==='note'}<button disabled={locked} onclick={retryRefresh}>Retry refresh</button>{/if}
      <button disabled={locked} onclick={finish}>Done</button>
    </div>
  {:else}
    <form onsubmit={submit}>
      <label>Destination directory
        <select bind:this={picker} value={destination} disabled={locked}
          onchange={event=>{destination=event.currentTarget.value;error='';persistDraft()}}>
          <option value="">Choose a Notes directory</option>
          {#if destination && !valid}<option value={destination} disabled>Directory unavailable</option>{/if}
          {#each folders as folder (folder.id)}
            <option value={folder.id}>{directoryPath(folder.id)}</option>
          {/each}
        </select>
      </label>
      {#if destination && !valid}
        <p role="status">Choose a replacement destination before saving.</p>
      {/if}
      {#if !folders.length}<p>Create a directory in Notes before saving a Quick Note.</p>{/if}
      <div class="quick-note-actions">
        {#if valid && destination===defaultDestination}
          <span>Default destination</span>
        {:else if valid}
          <button type="button" disabled={locked || Boolean(refreshPending)} onclick={()=>setDefault(destination)}>Set as default</button>
        {/if}
        {#if defaultDestination}
          <button type="button" disabled={locked || Boolean(refreshPending)} onclick={()=>setDefault('')}>Clear default</button>
        {/if}
      </div>
      <label>Note body
        <textarea rows="5" bind:this={editor} value={body} readonly={locked} required
          oninput={event=>{body=event.currentTarget.value;persistDraft()}}></textarea>
      </label>
      {#if owner && !draftError}<small>Unapplied input is stored in this browser in plain text.</small>{/if}
      {#if refreshPending==='default'}
        <p role="status">Default saved. Refresh Notes before making more changes.</p>
        <button type="button" disabled={locked} onclick={retryRefresh}>Retry refresh</button>
      {/if}
      {#if error}<p role="alert">{error}</p>{/if}
      {#if draftStatus}<p role="status">{draftStatus}</p>{/if}
      <div class="quick-note-actions">
        <button class="primary" disabled={locked || Boolean(refreshPending) || !valid || !body.trim()}>Save note</button>
        <button type="button" aria-disabled={locked} onclick={cancel}>Cancel</button>
      </div>
    </form>
  {/if}
</dialog>

<style>
  .quick-note {width:min(28rem,calc(100% - 2rem));max-height:calc(100% - 2rem);margin:auto 1rem 1rem auto;padding:1rem;border:1px solid var(--line);border-radius:.45rem;background:var(--paper);color:inherit}
  .quick-note::backdrop {background:#24363135}
  .quick-note h2 {margin-bottom:.6rem}
  .quick-note :is(select,textarea) {display:block;width:100%;padding:.35rem;font:inherit;color:inherit;background:var(--paper);border:1px solid var(--line);border-radius:.35rem}
  .quick-note textarea {resize:vertical}
  .quick-note p {margin:.2rem 0}
  .quick-note-actions {display:flex;align-items:center;flex-wrap:wrap;gap:.45rem}
  .quick-note-actions button {margin-left:0}
</style>
