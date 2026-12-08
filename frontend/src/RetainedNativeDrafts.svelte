<script lang="ts">
  // SPDX-License-Identifier: Apache-2.0
  import {onMount} from 'svelte'
  import {readClientContext,type ClientContext} from './api'
  import {createPersistentDraftStorage} from './persistent-drafts'
  import {listNativeDrafts,removeNativeDraft,sameDraftContext,validNativeContext,type NativeDraftRecord} from './native-drafts'

  let drafts=$state.raw<NativeDraftRecord[]>([])
  let viewing=$state.raw<NativeDraftRecord>()
  let pending=$state(false)
  let error=$state('')
  let live=true
  let currentOwner:ClientContext|undefined

  onMount(()=>{
    void refresh()
    return ()=>{live=false}
  })

  async function refresh(){
    pending=true
    error=''
    viewing=undefined
    try{
      const owner=await readClientContext()
      if(!live)return
      if(!validNativeContext(owner))throw new Error('Missing draft context')
      currentOwner=owner
      drafts=listNativeDrafts(createPersistentDraftStorage(owner,'experiences'),owner)
    }catch{
      if(live){drafts=[];error='Could not read retained drafts for this browser context.'}
    }finally{pending=false}
  }

  async function choose(record:NativeDraftRecord,discard=false){
    if(!currentOwner || pending)return
    const previous=currentOwner
    pending=true
    error=''
    viewing=undefined
    try{
      const owner=await readClientContext()
      if(!live)return
      if(!validNativeContext(owner) || !sameDraftContext(owner,previous) || !sameDraftContext(owner,record)){
        drafts=[]
        error='The active browser context changed. Refresh to check its retained drafts.'
        return
      }
      const storage=createPersistentDraftStorage(owner,'experiences')
      if(discard)removeNativeDraft(storage,record)
      const current=listNativeDrafts(storage,owner)
      drafts=current
      if(!discard)viewing=current.find(row=>row.kind===record.kind && row.target===record.target)
    }catch{
      if(live)error='Could not verify the current context or update this draft.'
    }finally{pending=false}
  }
</script>

<p>Drafts are stored in this browser. Resume the original context and open the editor to recover a draft. If the target is gone, copy the input or discard the draft here.</p>
<button disabled={pending} onclick={refresh}>Refresh retained drafts</button>
{#if error}<p role="status">{error}</p>{/if}
{#if !pending && !error && !drafts.length}<p>No native Experience drafts are retained here.</p>{/if}
<ul>
  {#each drafts as record (record.kind+':'+record.target)}
    <li>
      <p>{record.kind.replaceAll('-',' ')} · {record.target}</p>
      <button disabled={pending} onclick={()=>choose(record)}>View input</button>
      <button disabled={pending} onclick={()=>choose(record,true)}>Discard retained draft</button>
      {#if viewing?.kind===record.kind && viewing.target===record.target}
        {#if record.uncertain}<p>Check saved content before retrying. An earlier submission may have succeeded.</p>{/if}
        <dl>
          {#each Object.entries(record.fields) as [field,value]}
            <dt>{field}</dt><dd>{Array.isArray(value)?value.join(', '):value}</dd>
          {/each}
        </dl>
      {/if}
    </li>
  {/each}
</ul>

<style>
  li, dd {overflow-wrap:anywhere}
  dd {white-space:pre-wrap}
</style>
