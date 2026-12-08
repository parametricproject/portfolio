<script lang="ts">
  import {browserUUID} from './browser-uuid.ts'
  import {tick} from 'svelte'
  import type {NativeElement,StructuredElement} from './focus-contract'
  import type {StructuredDraft} from './work-draft'
  import {cardDropIndex,reorder} from './structured-content'
  import WorkReferences from './WorkReferences.svelte'
  let {draft=$bindable(),rows,disabled,dirty,transfer}:{
    draft:StructuredDraft;rows:NativeElement[];disabled:boolean;dirty:boolean
    transfer:(card:string,destination:string,index:number,sourceRevision:number,destinationRevision:number)=>void
  }=$props()
  let cards=$derived(draft.structured.cards ?? [])
  let columns=$derived(rows.filter((e):e is StructuredElement=>e.type==='wb01.kanban'))
  let selectedCard=$state('')
  let cardId=$derived(draft.controls?.cardId ?? selectedCard)
  let destination=$derived(draft.controls?.destination ?? '')
  let position=$derived(Number(draft.controls?.position ?? 1))
  function selectCard(id:string){
    if(cardId!==id)delete draft.controls
    selectedCard=id
  }
  function stage(target:string,value:string){
    const column=columns.find(c=>c.id===target)
    if(column)draft.controls={cardId,destination:target,destinationRevision:column.contentRevision,position:value}
  }
  let selected=$derived(cards.find(c=>c.id===cardId))
  let dst=$derived(columns.find(c=>c.id===(destination || draft.elementId)))
  let changed=$derived(!!draft.controls && dst?.contentRevision!==draft.controls.destinationRevision)
  let max=$derived((dst?.structured.cards?.length ?? 0)+1)
  let confirmation=$state(''),drag=$state<{id:number;control:HTMLElement;cardId:string;x:number;y:number;revision:number;revisions:Map<string,number>} >()
  let hover=$state(''),title=$state<HTMLInputElement>()
  export function focusField(){title?.focus({preventScroll:true})}
  export function cancelGesture(){
    const old=drag,active=!!drag || !!confirmation
    drag=undefined;hover='';confirmation=''
    if(old?.control.hasPointerCapture(old.id))old.control.releasePointerCapture(old.id)
    return active
  }
  $effect(()=>{const revision=draft.revision; if(disabled || drag && drag.revision!==revision)cancelGesture()})
  $effect(()=>{draft.revision;confirmation=''})
  function move(id:string,target:string,index:number,revision:number,targetRevision:number){
    if(disabled || draft.revision!==revision || !Number.isInteger(index) || index<0)return
    if(target===draft.elementId){
      draft.structured.cards=reorder(cards,cards.findIndex(c=>c.id===id),Math.min(index,cards.length-1))
      delete draft.controls
    }else if(!dirty)transfer(id,target,index,revision,targetRevision)
  }
  function down(e:PointerEvent,id:string){
    if(disabled || !e.isPrimary || e.button!==0)return
    e.preventDefault();e.stopPropagation()
    const control=e.currentTarget as HTMLElement
    control.focus({preventScroll:true});control.setPointerCapture(e.pointerId)
    selectCard(id)
    drag={id:e.pointerId,control,cardId:id,x:e.clientX,y:e.clientY,revision:draft.revision,revisions:new Map(columns.map(c=>[c.id,c.contentRevision]))}
  }
  function hit(e:PointerEvent){
    const node=document.elementFromPoint(e.clientX,e.clientY)
    const elementId=node?.closest<HTMLElement>('[data-element]')?.dataset.element
    const column=columns.find(c=>c.id===elementId)
    if(!column || column.locked || (dirty && column.id!==draft.elementId))return
    const target=node?.closest<HTMLElement>('[data-card-id]')
    const ordered=column.id===draft.elementId?cards:column.structured.cards ?? []
    const box=target?.getBoundingClientRect(),angle=(column.rotation ?? 0)*Math.PI/180
    const after=!!box && (e.clientY-box.top-box.height/2)*Math.cos(angle)-(e.clientX-box.left-box.width/2)*Math.sin(angle)>0
    const index=cardDropIndex(ordered.map(c=>c.id),target?.dataset.cardId,after,column.id===draft.elementId?drag?.cardId:undefined)
    return {column,index}
  }
  function end(e:PointerEvent){
    const active=drag
    if(active?.id!==e.pointerId)return
    const place=Math.hypot(active.x-e.clientX,active.y-e.clientY)>=5 && hit(e)
    cancelGesture()
    if(place)move(active.cardId,place.column.id,place.index,active.revision,active.revisions.get(place.column.id) ?? -1)
  }
  export async function focusCard(id:string,current:()=>boolean){
    if(!cards.some(c=>c.id===id))return
    selectCard(id)
    await tick()
    if(current() && !disabled)document.querySelector<HTMLElement>('[data-role="card-title-'+id+'"]')?.focus()
  }
  async function add(){
    const id=browserUUID()
    draft.structured.cards=[...cards,{id,title:'',body:'',references:[]}]
    selectCard(id)
    await tick();if(!disabled)document.querySelector<HTMLElement>('[data-role="card-title-'+id+'"]')?.focus()
  }
</script>
<fieldset class="column" {disabled}><legend>Kanban column</legend>
  <label>Column name <input bind:this={title} data-role={'column-title-'+draft.elementId} bind:value={draft.structured.title}/></label>
  {#each cards as card (card.id)}
    <div class="card" data-card-id={card.id}>
      <button class="handle" aria-label={'Drag '+(card.title || 'card')} onpointerdown={e=>down(e,card.id)}
        onpointermove={e=>{if(drag?.id===e.pointerId){const p=hit(e);hover=p?p.column.structured.title+' · position '+(p.index+1):''}}}
        onpointerup={end} onpointercancel={cancelGesture} onlostpointercapture={cancelGesture}>↕</button>
      <button aria-expanded={cardId===card.id} onclick={()=>{selectCard(card.id);confirmation=''}}>{card.title || 'New card'}</button>
      {#if cardId===card.id}
        <label>Card title <input data-role={'card-title-'+card.id} bind:value={card.title}/></label>
        <label>Body <textarea data-role={'card-body-'+card.id} bind:value={card.body}></textarea></label>
        <WorkReferences ids={card.references} files change={ids=>card.references=ids}/>
        <button onclick={()=>confirmation=card.id}>Remove card…</button>
        {#if confirmation===card.id}<span>Remove “{card.title || 'New card'}”?</span><button onclick={()=>confirmation=''}>Keep</button>
          <button onclick={()=>{draft.structured.cards=cards.filter(c=>c.id!==card.id);confirmation='';selectCard('')}}>Confirm removal</button>{/if}
      {/if}
    </div>
  {/each}
  <button onclick={add}>Add card</button>
  {#if selected}
    <label>Destination <select value={dst?.id} data-role={'card-destination-'+selected.id} onchange={e=>{stage(e.currentTarget.value,'1')}}>
      {#each columns as col,i (col.id)}<option value={col.id} disabled={col.locked}>{i+1}. {col.structured.title}</option>{/each}
    </select></label>
    <label>Position <input type="number" min="1" max={dst?.id===draft.elementId?cards.length:max} value={draft.controls?.position ?? 1} oninput={e=>{if(dst)stage(dst.id,e.currentTarget.value)}}/></label>
    <button disabled={changed || !dst || dst.locked || !Number.isInteger(position) || position<1 || position>(dst.id===draft.elementId?cards.length:max) || (dirty && dst.id!==draft.elementId)}
      onclick={()=>{if(dst)move(selected.id,dst.id,position-1,draft.revision,dst.contentRevision)}}>Move card</button>
    {#if changed}<span>Destination changed. Review the column and position again.</span>{/if}
    {#if dirty && dst?.id!==draft.elementId}<span>Apply the column edits before transferring.</span>{/if}
  {/if}
  {#if drag}<span role="status">{hover || 'Choose a destination column'}</span>{/if}
</fieldset>
<style>
  .column {margin:0;min-width:0;border:0;padding:.4rem}.column label {display:block}.card {border-top:1px solid var(--line);padding:.35rem 0}
  input,textarea,select {max-width:100%;box-sizing:border-box}.handle {touch-action:none;cursor:grab}
</style>
