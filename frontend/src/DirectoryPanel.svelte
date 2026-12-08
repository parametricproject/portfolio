<script lang="ts">
  import type {MilestoneProjection} from './focus-contract'
  import {onDestroy,tick,untrack} from 'svelte'
  import type {DirectoryChange, EntryKind} from './api'
  import {externalHref,noteVersion,type DirectoryIndex} from './directories'
  import {entryIcons} from './navigation'
  import {NativeDraftEditor} from './native-draft-editor.svelte'
  import NativeDraftControls from './NativeDraftControls.svelte'
  let {index,revision=0,selected,parent,treeLabel,busy,apply,enter,inspect,leave,onEditing,milestone,milestoneStatus,openMilestone,noteAuthor=false}: {
    milestone?:MilestoneProjection;milestoneStatus?:'loading'|'unavailable'|'ready';openMilestone?:()=>void;noteAuthor?:boolean;index:DirectoryIndex;revision?:number;selected:string;parent:string;treeLabel:string;busy:boolean
    apply:(input:DirectoryChange)=>Promise<boolean>;onEditing?:(editing:boolean)=>void;enter:()=>void;inspect?:(row:number)=>void;leave:()=>void
  }=$props()
  let item=$derived(index.nodes.get(selected)?.record)
  let contents=$derived(index.nodes.get(item?.kind==='directory' ? selected : !item ? parent : '')?.tile.children)
  let mode=$state<''|'create'|'edit'|'move'|'delete'>('')
  let baseline=$state<string>()
  let entryVersion=$derived(item && (noteVersion(item) ?? JSON.stringify([item.id,item.kind,item.label,item.body,item.parent,item.modifiedAt])))
  let noteChanged=$derived(baseline!==undefined && baseline!==entryVersion)
  let kind=$state<EntryKind>('directory')
  let label=$state(''),body=$state(''),destination=$state(''),before=$state('')
  let first=$state<HTMLElement>()
  let cancelButton=$state<HTMLButtonElement>()
  const draft=new NativeDraftEditor()
  onDestroy(()=>draft.detach())
  $effect(()=>{
    const input=treeLabel==='Notes' && kind==='text'?{body}:{label,body}
    if(draft.ready && !draft.candidate && (mode==='create' || mode==='edit'))untrack(()=>draft.capture(input))
  })
  async function begin(action:typeof mode){
    mode=action
    baseline=entryVersion
    onEditing?.(true)
    kind=action==='edit' && item ? item.kind : 'text'
    label=action==='edit' && item ? item.label : ''
    body=action==='edit' && item ? item.body : ''
    destination=parent || (treeLabel==='Notes' && item?.kind==='text' ? [...index.nodes.values()].find(n=>n.record.kind==='directory')?.record.id ?? '' : '')
    before=''
    if(action==='create' || action==='edit'){
      void draft.begin(treeLabel.toLowerCase()+'-'+action,action==='edit'?selected:(parent || 'root'),revision,
        treeLabel==='Notes' && kind==='text'?{body}:{label,body})
    }
    await tick();(action==='delete' ? cancelButton : first)?.focus()
  }
  function folderPath(id:string) {
    const labels=[]
    for(let node=index.nodes.get(id);node;node=index.nodes.get(node.record.parent)){
      if(node.record.id===selected)return null
      labels.unshift(node.record.label)
    }
    return [treeLabel,...labels].join(' › ')
  }
  export function cancelEditing(){
    if(!mode)return false
    if(!draft.clearWritten())return true
    endEditing()
    return true
  }
  function endEditing(){
    draft.detach()
    mode=''
    baseline=undefined
    onEditing?.(false)
    leave()
  }
  async function reviewNote(){
    baseline=entryVersion
    await tick()
    const target=mode==='delete' ? cancelButton : first
    target?.focus()
  }
  function openExternal(){
    const href=item?.kind==='url' && externalHref(item.body)
    if(href)window.open(href,'_blank','noopener,noreferrer')
  }
  async function submit(event:SubmitEvent){
    event.preventDefault()
    if(busy || noteChanged || draft.checking || draft.candidate)return
    let change:DirectoryChange
    if(mode==='create')change={action:'create',kind,label,body,parent}
    else if(mode==='edit' && item)change={action:'edit',id:selected,kind:item.kind,label:treeLabel==='Notes' && item.kind==='text'?'':label,body}
    else if(mode==='move')change={action:'move',id:selected,parent:destination,before}
    else if(mode==='delete')change={action:'delete',id:selected,confirm:true}
    else return
    const submitted=mode==='create' || mode==='edit'?draft.submitting(treeLabel==='Notes' && kind==='text'?{body}:{label,body}):undefined
    if(await apply(change)){
      if(submitted)draft.clearWritten(submitted)
      if(cancelButton?.isConnected)endEditing()
    }
  }
</script>

{#if !mode}
  {#if item?.originalTitle}<p>Original title: {item.originalTitle}</p>{/if}
  {#if item?.kind==='text'}<p class="entry-text">{item.body}</p>{/if}
  {#if item?.kind==='url'}
    <p class={inspect ? "skill-url" : undefined}>{item.body}</p>
    {#if externalHref(item.body)}<button onclick={openExternal}>Open external link</button>{/if}
  {/if}
  {#if item?.kind==='milestone'}
    {#if milestone}
      <p>{milestone.projectName} · {milestone.completed ? 'Complete' : 'Incomplete'}</p>
      {#if milestone.date}<p>Target date: {milestone.date}</p>{/if}
      {#if openMilestone}<button disabled={busy} onclick={openMilestone}>Open source Project</button>{/if}
    {:else}
      <p>{milestoneStatus==='ready' ? 'This Milestone is missing.' : milestoneStatus==='unavailable' ? 'Could not check this Milestone.' : 'Checking Milestone…'}</p>
    {/if}
  {/if}
  {#if inspect && contents}
    {#if contents.length}
      <ul class="skill-contents" aria-label="Directory contents">
        {#each contents as child,row (child.id)}
          {@const record=index.nodes.get(child.id!)!.record}
          <li>
            <button onclick={()=>inspect(row)} aria-label={record.label+', '+(record.kind==='url'?'link':record.kind)}>
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">
                <path d={entryIcons[record.kind]}/>
              </svg>
              <span>
                <strong>{record.label}</strong>
                {#if record.body && record.kind!=='milestone'}<span class="skill-preview">{record.body}</span>{/if}
              </span>
            </button>
          </li>
        {/each}
      </ul>
    {:else}
      <p>This directory is empty.</p>
    {/if}
  {/if}
  {#if item?.kind==='directory'}<button onclick={enter}>Open directory</button>{/if}
  {#if treeLabel==='Notes' && item?.kind==='text'}
    <p><small>Created {new Date(item.createdAt!).toLocaleString()} · Edited {new Date(item.modifiedAt!).toLocaleString()}</small></p>
  {/if}
  {#if noteAuthor}
    <button onclick={()=>begin('create')}>New note</button>
  {/if}
  {#if item}
    {#if item.kind!=='milestone'}<button onclick={()=>begin('edit')}>{item.kind==='directory'?'Rename':'Edit'}</button>{/if}
    <button onclick={()=>begin('move')}>Move…</button>
    <button onclick={()=>begin('delete')}>{item.kind==='milestone'?'Remove reference…':'Delete…'}</button>
  {/if}
{:else}
  <form onsubmit={submit}>
    {#if noteChanged}
      {#if item}
        <p role="alert">This {treeLabel==='Notes'?'note':'entry'} changed. Review the saved version before continuing.</p>
        <details><summary>Current saved note</summary><p class="entry-text">{item.body}</p><p>Directory: {folderPath(item.parent)}</p></details>
        <button type="button" onclick={reviewNote}>Continue with my changes</button>
      {:else}
        <p role="alert">This note was removed. You can copy your draft before closing the editor.</p>
      {/if}
    {/if}
    {#if mode==='edit' || mode==='create'}
      {#if treeLabel==='Notes' && kind==='text'}
        <label>Note body <textarea rows="6" required bind:this={first} bind:value={body}></textarea></label>
      {:else}
      <label>Name <input required bind:this={first} bind:value={label}/></label>
      {#if kind==='text'}<label>Text <textarea rows="5" bind:value={body}></textarea></label>{/if}
      {#if kind==='url'}<label>HTTP or HTTPS URL <input type="url" required bind:value={body}/></label>{/if}
      {/if}
      <NativeDraftControls {draft} {revision} {busy} targetAvailable={!noteChanged && (mode==='create' || !!item)}
        apply={input=>{
          if(typeof input.label==='string')label=input.label
          if(typeof input.body==='string')body=input.body
        }}/>
    {:else if mode==='move'}
      <label>Destination <select bind:this={first} bind:value={destination} onchange={()=>before=''}>
        {#if treeLabel!=='Notes' || item?.kind!=='text'}<option value="">{treeLabel}</option>{/if}
        {#each index.nodes.values() as node}
          {#if node.record.kind==='directory' && folderPath(node.record.id)}<option value={node.record.id}>{folderPath(node.record.id)}</option>{/if}
        {/each}
      </select></label>
      <label>Position <select bind:value={before}>
        <option value="">At end</option>
        {#each index.nodes.values() as node}
          {#if node.record.parent===destination && node.record.id!==selected}<option value={node.record.id}>Before {node.record.label}</option>{/if}
        {/each}
      </select></label>
    {:else}
      {#if item?.kind==='milestone'}<p>Remove this reference from Skills? The source Milestone is kept.</p>
      {:else}<p>Permanently delete “{item?.label}”{item?.kind==='directory'?' and everything inside it':''}?</p>{/if}
    {/if}
    <button type="button" data-cancel-editor disabled={busy} bind:this={cancelButton} onclick={cancelEditing}>Cancel</button>
    <button disabled={busy || noteChanged || draft.checking || !!draft.candidate}>{mode==='delete'?(item?.kind==='milestone'?'Remove reference':'Confirm deletion'):mode==='move'?'Move entry':'Save entry'}</button>
  </form>
{/if}
