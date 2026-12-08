<script lang="ts">
  import {tick,untrack} from 'svelte'
  import type {ListItem} from './focus-contract'
  import {blankNewItem,newItem,type WorkDraft} from './work-draft'
  import WorkReferences from './WorkReferences.svelte'
  let {draft=$bindable(),disabled,initialItemId='',overlay=false}:{
    draft:WorkDraft;disabled:boolean;initialItemId?:string;overlay?:boolean
  }=$props()
  let itemKey=$state(untrack(()=>initialItemId || draft.work.items[0]?.id || ''))
  const keys=new WeakMap<object,string>()
  const fieldKeys=new Map<string,string>()
  let serial=0
  let title=$state<HTMLInputElement>(),itemTitle=$state<HTMLInputElement>()
  function key(item:ListItem){
    if(item.id)return item.id
    let value=keys.get(item)
    if(!value){value='draft-'+(++serial);keys.set(item,value)}
    return value
  }
  let items=$derived(draft.work.items)
  let index=$derived(items.findIndex(row=>key(row)===itemKey))
  let item=$derived(items[index])
  let itemRole=$derived(draft.elementId+'-'+(fieldKeys.get(itemKey) ?? itemKey))
  let removal=$state<{key:string;revision:number}>()
  $effect(()=>{
    if(!itemKey && items.length)itemKey=key(items[0])
    if(removal && (removal.key!==itemKey || removal.revision!==draft.revision || draft.conflict || disabled))removal=undefined
  })
  export function acceptIds(saved:ListItem[]){
    if(!item || item.id)return
    if(blankNewItem(item)){itemKey='';return}
    const position=items.slice(0,index).filter(row=>!blankNewItem(row)).length
    if(saved[position]?.id){
      const id=saved[position].id
      fieldKeys.set(id,itemKey)
      itemKey=id
    }
  }
  export function cancelRemoval(){
    if(!removal)return false
    removal=undefined
    return true
  }
  export function focusField(){(item && initialItemId ? itemTitle : title)?.focus({preventScroll:true})}
  async function add(){
    items.push(newItem())
    itemKey=key(items[items.length-1])
    await tick()
    if(!overlay)itemTitle?.focus()
  }
  function move(step:number){
    if(index<0 || index+step<0 || index+step>=items.length)return
    const next=[...items],row=next.splice(index,1)[0]
    next.splice(index+step,0,row)
    draft.work.items=next
  }
  function remove(){
    if(!item || !removal || removal.key!==key(item) || removal.revision!==draft.revision)return
    const position=index
    items.splice(position,1);removal=undefined
    itemKey=items.length ? key(items[Math.min(position,items.length-1)]) : ''
  }
</script>
<fieldset class="work-fields" {disabled}>
  <legend>{draft.type==='wb07.milestone'?'Milestone':'Reminder/List'}</legend>
  <label>Title <input bind:this={title} data-role={'work-title-'+draft.elementId} bind:value={draft.work.title}/></label>
  {#if draft.type==='wb07.milestone'}
    <label><input type="checkbox" data-role={'work-complete-'+draft.elementId} bind:checked={draft.work.completed}/> Complete</label>
    <label>Target date <input type="date" data-role={'work-date-'+draft.elementId} value={draft.work.date}
      onchange={e=>{draft.work.date=e.currentTarget.value;if(!draft.work.date)draft.work.notify=false}}/></label>
    <label><input type="checkbox" disabled={!draft.work.date} bind:checked={draft.work.notify}/> Notify on target date</label>
    <WorkReferences ids={draft.work.references} change={ids=>draft.work.references=ids}/>
  {:else}
    <label>Item <select data-role={'list-item-'+draft.elementId} bind:value={itemKey}>
      {#if !items.length}<option value="">No items</option>{:else if itemKey && !item}<option value={itemKey} disabled>Unavailable item</option>{/if}
      {#each items as row,i (key(row))}<option value={key(row)}>{i+1}. {row.title || 'Untitled item'}</option>{/each}
    </select></label>
    <button onclick={add}>Add item</button>
    {#if item}
      {#if item.id && !draft.savedWork.items.some(row=>row.id===item.id)}
        <span role="alert">This item was removed in the saved list.</span>
        <button onclick={()=>{item.id='';itemKey=key(item)}}>Keep as a new item</button>
      {/if}
      <label>Item title <input bind:this={itemTitle} data-role={'item-title-'+itemRole} bind:value={item.title}/></label>
      <label><input type="checkbox" data-role={'item-complete-'+itemRole} bind:checked={item.completed}/> Complete</label>
      <label>Reminder date (optional) <input type="date" data-role={'item-date-'+itemRole} value={item.date} onchange={e=>{
        item.date=e.currentTarget.value
        if(!item.date){item.time='';item.recurrence=''}
      }}/></label>
      <label>Local time (optional) <input type="time" data-role={'item-time-'+itemRole} disabled={!item.date} bind:value={item.time}/></label>
      <label>Repeat <select data-role={'item-repeat-'+itemRole} disabled={!item.date} bind:value={item.recurrence}>
        <option value="">Once</option>{#each ['daily','weekly','monthly','yearly'] as frequency}<option value={frequency}>{frequency}</option>{/each}
      </select></label>
      {#key itemKey}<WorkReferences ids={item.references} files change={ids=>item.references=ids}/>{/key}
      <button disabled={index<=0} onclick={()=>move(-1)}>Move item up</button>
      <button disabled={index===items.length-1} onclick={()=>move(1)}>Move item down</button>
      {#if removal}
        <span>Remove “{item.title || 'Untitled item'}”?</span>
        <button onclick={()=>removal=undefined}>Keep item</button><button onclick={remove}>Confirm removal</button>
      {:else}<button onclick={()=>removal={key:itemKey,revision:draft.revision}}>Remove item…</button>{/if}
    {/if}
  {/if}
</fieldset>
<style>
  .work-fields {grid-column:2;min-width:0;max-height:32vh;overflow:auto;margin:0;padding:.4rem .65rem;border:1px solid var(--line)}
  legend {font-weight:650}label,button {display:inline-block;margin:.15rem}input,select {max-width:100%}
</style>
