<script lang="ts">
  import {onDestroy,tick,untrack} from 'svelte'
  import {reminderSchedule,reminderScheduleFields} from './reminders'
  import {writeReminder,type Reminder,type ReminderChange,type Recurrence} from './api'
  import ContextLinksButton from './ContextLinksButton.svelte'
  import {NativeDraftEditor} from './native-draft-editor.svelte'
  import NativeDraftControls from './NativeDraftControls.svelte'
  let {record,group,busy,change,enter,leave,expired,backBinding}:{
    record?:Reminder;group:string;busy:boolean;enter?:()=>void;leave:()=>void;expired:()=>void;backBinding:string
    change:(job:()=>Promise<unknown>,success:string)=>Promise<void>
  }=$props()
  let mode=$state<''|'create'|'edit'|'delete'>('')
  let title=$state(''),description=$state(''),date=$state(''),clock=$state('')
  let recurrence=$state<Recurrence>('')
  let first=$state<HTMLInputElement>(),cancelButton=$state<HTMLButtonElement>()
  const draft=new NativeDraftEditor()
  onDestroy(()=>draft.detach())
  function fields(){return {title,description,date,clock,recurrence}}
  $effect(()=>{
    const input=fields()
    if(draft.ready && !draft.candidate && (mode==='create' || mode==='edit'))untrack(()=>draft.capture(input))
  })
  async function begin(next:typeof mode){
    const r=next==='edit'?record:undefined
    mode=next;title=r?.title??'';description=r?.description??'';recurrence=r?.recurrence??''
    const fields=reminderScheduleFields(r)
    date=fields.date;clock=fields.clock
    if(next==='create' || next==='edit')void draft.begin('reminder-'+next,r?.id ?? 'root',r?.revision ?? 0,{title,description,date,clock,recurrence})
    await tick();(next==='delete'?cancelButton:first)?.focus()
  }
  export function cancelEditing(){
    if(!mode)return false
    if(!busy && draft.clearWritten()){draft.detach();mode='';leave()}
    return true
  }
  async function persist(input:ReminderChange){
    let saved=false
    const submitted=input.action==='create' || input.action==='edit'?draft.submitting(fields()):undefined
    await change(async()=>{
      await writeReminder(input)
      if(submitted)draft.clearWritten(submitted)
      saved=true
    },'Reminder updated.')
    if(saved){draft.detach();mode='';leave()}
  }
  function submit(event:SubmitEvent){
    event.preventDefault()
    if(busy || draft.checking || draft.candidate)return
    const fields={title,description,...reminderSchedule(date,clock,mode==='edit'?record:undefined),recurrence:date?recurrence:'' as Recurrence}
    if(mode==='create')void persist({action:'create',...fields})
    if(mode==='edit' && record)void persist({action:'edit',id:record.id,revision:record.revision,...fields})
  }
</script>

{#if mode==='create' || mode==='edit'}
  <form onsubmit={submit}>
    <label>Title <input bind:this={first} bind:value={title} required/></label>
    <label>Description <textarea rows="4" bind:value={description}></textarea></label>
    <label>Date <input type="date" bind:value={date}/></label>
    {#if date}
      <label>Local time (optional) <input type="time" bind:value={clock}/></label>
      <p>Leave the time blank to use the default in Settings → Notifications.</p>
      <label>Repeat <select bind:value={recurrence}>
        <option value="">Once</option><option value="daily">Daily</option><option value="weekly">Weekly</option><option value="monthly">Monthly</option><option value="yearly">Yearly</option>
      </select></label>
    {/if}
    <NativeDraftControls {draft} revision={mode==='edit'?record?.revision ?? 0:0} {busy}
      apply={input=>{
        if(typeof input.title==='string')title=input.title
        if(typeof input.description==='string')description=input.description
        if(typeof input.date==='string')date=input.date
        if(typeof input.clock==='string')clock=input.clock
        if(input.recurrence==='' || input.recurrence==='daily' || input.recurrence==='weekly' || input.recurrence==='monthly' || input.recurrence==='yearly')recurrence=input.recurrence
      }}/>
    <button type="button" onclick={cancelEditing}>Cancel</button><button disabled={busy || draft.checking || !!draft.candidate}>Save reminder</button>
  </form>
{:else if mode==='delete' && record}
  <p>Delete “{record.title}”?</p>
  <button bind:this={cancelButton} onclick={cancelEditing}>Cancel</button>
  <button disabled={busy} onclick={()=>record && persist({action:'delete',id:record.id,revision:record.revision,confirm:true})}>Confirm deletion</button>
{:else}
  {#if enter}<button onclick={enter}>Open {group}</button>{/if}
  {#if record}
    <p class="entry-text">{record.description}</p>
    <p>{record.dateOnly ? record.dateOnly+' · Default notification time' : record.due===null ? 'Unscheduled' : new Date(record.due*1000).toLocaleString()}{record.recurrence?' · '+record.recurrence:''}</p>
    <button onclick={()=>begin('edit')}>Edit reminder</button>
    <button disabled={busy} onclick={()=>record && persist({action:record.completed?'reopen':'complete',id:record.id,revision:record.revision})}>{record.completed?'Reopen':'Complete'}</button>
    <button onclick={()=>begin('delete')}>Delete…</button>
    <ContextLinksButton context="reminders" ownerId={record.id} {busy} {expired} {backBinding}/>
  {/if}
  <button onclick={()=>begin('create')}>Add reminder</button>
{/if}
