<script lang="ts">
  import {onDestroy,tick,untrack} from 'svelte'
  import type {DirectoryChange, EntryKind, TreeName} from './api'
  import type {MilestoneProjection} from './focus-contract'
  import {NativeDraftEditor} from './native-draft-editor.svelte'
  import NativeDraftControls from './NativeDraftControls.svelte'
  let {parent,revision=0,busy,apply,tree,milestones}:{
    tree:TreeName; milestones?:MilestoneProjection[]; parent:string; revision?:number; busy:boolean; apply:(input:DirectoryChange)=>Promise<boolean>
  }=$props()
  let stage=$state<'closed'|'choices'|EntryKind>('closed')
  let name=$state(''),body=$state('')
  let trigger=$state<HTMLButtonElement>(),firstAction=$state<HTMLButtonElement>(),field=$state<HTMLElement>()
  const title=$derived(tree==='notes'?'New directory':'Create entry')
  const draft=new NativeDraftEditor()
  onDestroy(()=>draft.detach())
  $effect(()=>{
    const input={name,body}
    if(draft.ready && !draft.candidate && stage!=='closed' && stage!=='choices')untrack(()=>draft.capture(input))
  })
  function startDraft(kind:EntryKind){
    void draft.begin(tree+'-create-'+kind,parent || 'root',revision,{name:'',body:''})
  }
  async function open(){
    stage=tree==='notes'?'directory':'choices'
    name='';body=''
    if(stage==='directory')startDraft(stage)
    await tick()
    const first=tree==='notes'?field:firstAction
    first?.focus()
  }
  async function choose(kind:EntryKind){
    stage=kind
    startDraft(kind)
    await tick()
    field?.focus()
  }
  async function cancel(){
    if(busy || !draft.clearWritten())return
    draft.detach()
    stage='closed'
    await tick()
    trigger?.focus()
  }
  async function submit(event:SubmitEvent){
    event.preventDefault()
    if(stage==='closed' || stage==='choices' || busy || draft.checking || draft.candidate)return
    if(stage==='milestone' && !milestones?.some(row=>row.elementId===body))return
    const submitted=draft.submitting({name,body})
    if(await apply({action:'create',kind:stage,label:name,parent,...(stage==='directory'?{}:{body})})){
      if(submitted)draft.clearWritten(submitted)
      draft.detach()
      stage='closed'
    }
  }
</script>

<div class="column-create compact" data-create-entry={tree!=='notes' && stage!=='closed' ? '' : undefined}
  onfocusout={event=>{
    if(tree!=='notes' && event.relatedTarget instanceof Node && !event.currentTarget.contains(event.relatedTarget)){
      draft.detach()
      stage='closed'
    }
  }}>
  <button bind:this={trigger} aria-label={title} title={title} aria-expanded={stage!=='closed'}
    onclick={()=>stage==='closed'?open():cancel()}>+</button>
  {#if stage==='choices'}
    <div class="creation-actions" role="group" aria-label="Creation actions">
      <button bind:this={firstAction} onclick={()=>choose('directory')}>Create directory</button>
      <button onclick={()=>choose('text')}>Create text entry</button>
      <button onclick={()=>choose('url')}>Add URL reference</button>
      {#if tree==='skills'}<button onclick={()=>choose('milestone')}>Add Milestone reference</button>{/if}
      <button data-cancel-editor onclick={cancel}>Cancel</button>
    </div>
  {:else if stage!=='closed'}
    <form onsubmit={submit}>
      {#if stage==='milestone'}
        <label>Project Milestone
          <select required bind:this={field} bind:value={body}>
            <option value="">Choose a Milestone</option>
            {#each milestones ?? [] as row (row.elementId)}
              <option value={row.elementId}>{row.projectName} › {row.title}</option>
            {/each}
          </select>
        </label>
        {#if !milestones?.length}<p>No Milestones available.</p>{/if}
      {:else}
        <label>{stage==='directory'?'Directory name':'Name'} <input required bind:this={field} bind:value={name}/></label>
      {/if}
      {#if stage==='text'}<label>Text <textarea rows="5" bind:value={body}></textarea></label>{/if}
      {#if stage==='url'}<label>HTTP or HTTPS URL <input type="url" required bind:value={body}/></label>{/if}
      <NativeDraftControls {draft} {revision} {busy} apply={input=>{
        if(typeof input.name==='string')name=input.name
        if(typeof input.body==='string')body=input.body
      }}/>
      <button type="button" data-cancel-editor onclick={cancel}>Cancel</button>
      <button disabled={busy || draft.checking || !!draft.candidate || (stage==='milestone' && !body)}>{stage==='directory'?'Create directory':'Save entry'}</button>
    </form>
  {/if}
</div>
