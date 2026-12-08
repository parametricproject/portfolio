<script lang="ts">
  import {getContext,onDestroy} from 'svelte'
  import {mediaV1} from './api'
  import {ImagePreviews,imageContext} from './image-previews'
  import {projectSources} from './project-sources.svelte'
  let {choose,checking=$bindable(false),disabled=false,label='Managed image',scope='placement-'}:{checking?:boolean;choose:(id:string,width:number,height:number)=>void;disabled?:boolean;label?:string;scope?:string}=$props()
  const cache=getContext<ImagePreviews>(imageContext),sources=projectSources()
  let status=$state(''),picked=$state(''),generation=0
  let release:(()=>void)|undefined,upload:AbortController|undefined
  onDestroy(()=>{generation++;release?.();upload?.abort();checking=false})
  async function inspect(id:string,token:number){
    if(!id || token!==generation)return
    const lease=cache.acquire(id,sources.choices().find(s=>s.id===id)?.revision)
    release=lease.release
    try{
      const result=await lease.ready
      if(token!==generation || !lease.current())return
      picked=id;status='';choose(id,result.width,result.height)
    }finally{lease.release()}
  }
  async function pick(id:string,file:File|undefined=undefined){
    const owner=cache.syncOwner()
    const token=++generation
    release?.();upload?.abort()
    checking=true;status='Checking image…'
    try{
      if(file){
        upload=new AbortController()
        const source=await mediaV1.importFile(file,undefined,upload.signal)
        if(token!==generation || owner!==cache.syncOwner())return
        window.dispatchEvent(new Event('portfolio-sources-changed'))
        id=source.id
      }
      await inspect(id,token)
    }catch{if(token===generation)status='Could not use this image. Choose a supported still image.'}
    finally{if(token===generation)checking=false}
  }
</script>
<fieldset {disabled}><legend>{label}</legend>
  <label>File <select data-role={scope+'image-source'} value={picked} onchange={e=>{const id=e.currentTarget.value;e.currentTarget.value=picked;if(id)void pick(id)}}>
    <option value="">Choose a file</option>{#each sources.choices().filter(s=>s.kind==='file') as file}<option value={file.id}>{sources.option(file)}</option>{/each}
  </select></label>
  <label>Import image <input data-role={scope+'image-import'} type="file" accept="image/png,image/jpeg,image/webp" onchange={e=>{const input=e.currentTarget,file=input.files?.[0];input.value='';if(file)void pick('',file)}}/></label>
  {#if status}<span role="status">{status}</span>{/if}
</fieldset>
<style>fieldset {min-width:0}label {display:block}input,select {max-width:100%}</style>
