<script lang="ts">
  import {onDestroy,untrack} from 'svelte'
  import {readNotificationPolicy,saveNotificationPolicy,RequestError} from './api'
  import type {FocusScope,NotificationPolicy} from './focus-contract'
  let {scope,focusId='',expired}:{scope:FocusScope;focusId?:string;expired:()=>void}=$props()
  let policy=$state<NotificationPolicy>(),busy=$state(false),message=$state('')
  let generation=0
  onDestroy(()=>{generation++})
  async function load(owner=scope,id=focusId){
    const request=++generation
    policy=undefined;busy=true;message=''
    try{
      const next=await readNotificationPolicy(owner,id)
      if(request===generation)policy=next
    }catch(error){
      if(request===generation){message='Notifications could not be loaded.';if(error instanceof RequestError && error.status===401)expired()}
    }finally{if(request===generation)busy=false}
  }
  $effect(()=>{const owner=scope,id=focusId;untrack(()=>void load(owner,id))})
  async function save(enabled:boolean|null){
    if(!policy || busy)return
    const request=generation
    busy=true
    try{
      const next=await saveNotificationPolicy(scope,focusId,policy.revision,focusId?'focus':'project',enabled)
      if(request===generation){policy=next;message=''}
    }catch(error){
      if(request!==generation)return
      if(error instanceof RequestError && error.status===401){expired();return}
      await load()
      if(request+1===generation && policy)message='Review the current notification setting before changing it again.'
    }finally{if(request===generation)busy=false}
  }
</script>
{#if policy}
  {#if focusId}
    <label>Focus notifications <select disabled={busy}
      value={policy.focusOverride===null?'inherit':policy.focusOverride?'on':'off'} onchange={e=>{
        const next=e.currentTarget.value
        e.currentTarget.value=policy?.focusOverride===null?'inherit':policy?.focusOverride?'on':'off'
        void save(next==='inherit'?null:next==='on')
      }}>
      <option value="inherit">Use Project setting ({policy.projectEnabled?'on':'off'})</option>
      <option value="on">On</option><option value="off">Off</option>
    </select></label>
  {:else}
    <label><input type="checkbox" disabled={busy} checked={policy.projectEnabled} onchange={e=>{
      const next=e.currentTarget.checked
      e.currentTarget.checked=!!policy?.projectEnabled;void save(next)
    }}/> Project notifications</label>
  {/if}
{:else if !busy}<button onclick={()=>load()}>Reload notifications</button>{/if}
{#if message}<span role="status">{message}</span>{/if}
