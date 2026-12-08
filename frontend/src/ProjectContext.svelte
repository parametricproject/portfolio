<script lang="ts">
  import {onDestroy,tick,untrack} from 'svelte'
  import {deleteProject,renameProject,moveProject,writeProjectFolder,type Project} from './api'
  import {projectDestinations,type ProjectFolder} from './project-column'
  import {NativeDraftEditor} from './native-draft-editor.svelte'
  import NativeDraftControls from './NativeDraftControls.svelte'

  let {project,folder,folders,emptyFolder,busy,change,launch,enter,leave}:{
    project?:Project;folder?:ProjectFolder;folders:Map<string,ProjectFolder>;emptyFolder:boolean;busy:boolean
    change:(job:()=>Promise<unknown>,message:string)=>Promise<void>
    launch:(project:Project)=>Promise<void>;enter:()=>void;leave:()=>void
  }=$props()
  let target=$derived(project ?? folder)
  let parent=$derived(project?.folderId ?? folder?.parentId ?? '')
  let destinations=$derived(projectDestinations(folders,folder?.id ?? ''))
  let operation=$state<''|'rename'|'move'|'delete'>('')
  let input=$state('')
  let destination=$state('')
  let first=$state<HTMLElement>()
  const draft=new NativeDraftEditor()
  onDestroy(()=>draft.detach())
  $effect(()=>{
    const fields={name:input,destination}
    if(draft.ready && !draft.candidate && (operation==='rename' || operation==='move'))untrack(()=>draft.capture(fields))
  })

  async function begin(kind:'rename'|'move'|'delete'){
    operation=kind
    input=kind==='rename'?target?.name ?? '':''
    destination=parent
    if(target && kind!=='delete')void draft.begin((project?'project-':'folder-')+kind,target.id,target.revision,{name:input,destination})
    await tick()
    first?.focus()
  }
  export function cancelEditing(){
    if(!operation)return false
    if(busy || !draft.clearWritten())return true
    endEditing()
    return true
  }
  function endEditing(){
    draft.detach()
    operation=''
    leave()
  }
  async function submit(event:SubmitEvent){
    event.preventDefault()
    const action=operation
    if(busy || !action || !target || draft.checking || draft.candidate)return
    if(action==='delete' && (input!==target.name || (folder && !emptyFolder)))return
    if(action==='rename' && !input.trim())return
    if(action==='move' && (destination===parent || (destination && !destinations.some(item=>item.id===destination))))return
    let committed=false
    const submitted=action==='delete'?undefined:draft.submitting({name:input,destination})
    await change(async()=>{
      if(project){
        if(action==='rename')await renameProject(project,input)
        else if(action==='move')await moveProject(project,destination)
        else await deleteProject(project,input)
      }else if(folder){
        const {id,revision}=folder
        if(action==='rename')await writeProjectFolder({action,id,revision,name:input})
        else if(action==='move')await writeProjectFolder({action,id,revision,parentId:destination})
        else await writeProjectFolder({action,id,revision,confirmation:input})
      }
      if(submitted)draft.clearWritten(submitted)
      committed=true
    },project?'Project updated.':'Folder updated.')
    if(committed)endEditing()
  }
</script>

{#if target}
  {#if operation}
    <form onsubmit={submit}>
      {#if operation==='move'}
        <label>Destination
          <select bind:this={first} bind:value={destination}>
            <option value="">Projects</option>
            {#each destinations as item (item.id)}<option value={item.id}>{item.label}</option>{/each}
          </select>
        </label>
      {:else}
        <label>{operation==='rename' ? 'Name' : 'Type the displayed name to confirm deletion'}
          <input required bind:this={first} bind:value={input}/>
        </label>
      {/if}
      {#if operation!=='delete'}
        <NativeDraftControls {draft} revision={target.revision} {busy} apply={fields=>{
          if(typeof fields.name==='string')input=fields.name
          if(typeof fields.destination==='string')destination=fields.destination
        }}/>
      {/if}
      <button type="button" data-cancel-editor onclick={cancelEditing}>Cancel</button>
      <button disabled={busy || draft.checking || !!draft.candidate || (operation==='delete' ? input!==target.name : operation==='move' ? destination===parent : !input.trim())}>
        {operation==='delete'?'Confirm deletion':operation==='move'?'Move':'Save name'}
      </button>
    </form>
  {:else}
    {#if project}
      <button disabled={busy} onclick={()=>project && launch(project)}>Open Project</button>
    {:else}
      <button onclick={enter}>Open folder</button>
    {/if}
    <button disabled={busy} onclick={()=>begin('rename')}>Rename</button>
    <button disabled={busy} onclick={()=>begin('move')}>Move…</button>
    <button disabled={busy || (!!folder && !emptyFolder)} onclick={()=>begin('delete')}>{project?'Delete Project…':'Delete folder…'}</button>
    {#if folder && !emptyFolder}<p>Empty this folder before deleting it.</p>{/if}
  {/if}
{/if}
