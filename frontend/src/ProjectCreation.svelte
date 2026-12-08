<script lang="ts">
  import {onDestroy,tick,untrack} from 'svelte'
  import {createProject,writeProjectFolder} from './api'
  import {NativeDraftEditor} from './native-draft-editor.svelte'
  import NativeDraftControls from './NativeDraftControls.svelte'

  let {parent,parentRevision=0,busy,change,selectFolder}:{
    parent:string;parentRevision?:number;busy:boolean
    change:(job:()=>Promise<unknown>,message:string)=>Promise<void>
    selectFolder:(id:string)=>void
  }=$props()
  let stage=$state<''|'choices'|'project'|'folder'>('')
  let name=$state('')
  let trigger=$state<HTMLButtonElement>()
  let first=$state<HTMLButtonElement>()
  let field=$state<HTMLInputElement>()
  const draft=new NativeDraftEditor()
  onDestroy(()=>draft.detach())
  $effect(()=>{
    const input={name}
    if(draft.ready && !draft.candidate && (stage==='project' || stage==='folder')){
      untrack(()=>draft.capture(input))
    }
  })

  async function open(){
    name=''
    stage='choices'
    await tick()
    first?.focus()
  }
  async function choose(kind:'project'|'folder'){
    stage=kind
    void draft.begin('create-'+kind,parent || 'root',parentRevision,{name:''})
    await tick()
    field?.focus()
  }
  async function cancel(){
    if(busy || !draft.clearWritten())return
    draft.detach()
    stage=''
    await tick()
    trigger?.focus()
  }
  async function submit(event:SubmitEvent){
    event.preventDefault()
    if(busy || draft.checking || draft.candidate || !name.trim() || (stage!=='project' && stage!=='folder'))return
    const kind=stage
    let committed=false
    let folderId=''
    const submitted=draft.submitting({name})
    await change(async()=>{
      if(kind==='project')await createProject(name,parent)
      else folderId=(await writeProjectFolder({action:'create',parentId:parent,name})).id
      if(submitted)draft.clearWritten(submitted)
      committed=true
    },kind==='project'?'Project initiated.':'Folder created.')
    if(!committed)return
    draft.detach()
    stage=''
    if(folderId)selectFolder(folderId)
  }
</script>

<div class="column-create compact" data-create-entry={stage ? '' : undefined}
  onfocusout={event=>{
    if(event.relatedTarget instanceof Node && !event.currentTarget.contains(event.relatedTarget)){
      draft.detach()
      stage=''
    }
  }}>
  <button bind:this={trigger} aria-label="Create in Projects" title="Create in Projects" aria-expanded={!!stage}
    onclick={()=>stage ? cancel() : open()}>+</button>
  {#if stage==='choices'}
    <div class="creation-actions" role="group" aria-label="Project creation actions">
      <button bind:this={first} onclick={()=>choose('project')}>New Project</button>
      <button onclick={()=>choose('folder')}>New folder</button>
      <button data-cancel-editor onclick={cancel}>Cancel</button>
    </div>
  {:else if stage}
    <form onsubmit={submit}>
      <label>{stage==='project'?'Project name':'Folder name'} <input required bind:this={field} bind:value={name}/></label>
      <NativeDraftControls {draft} revision={parentRevision} {busy} apply={input=>{if(typeof input.name==='string')name=input.name}}/>
      <button type="button" data-cancel-editor onclick={cancel}>Cancel</button>
      <button disabled={busy || draft.checking || !!draft.candidate || !name.trim()}>{stage==='project'?'Create Project':'Create folder'}</button>
    </form>
  {/if}
</div>
