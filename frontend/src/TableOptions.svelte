<script lang="ts">
  import {tick} from 'svelte'
  import type {StructuredDraft} from './work-draft'
  import {projectSources} from './project-sources.svelte'
  import {cellKinds,conversionPreview,reorder,rowLabels,type CellKind} from './structured-content'
  let {draft=$bindable(),rowId=$bindable(),colId=$bindable(),open=$bindable(),disabled,returnToGrid}:{
    draft:StructuredDraft;rowId:string;colId:string;open:boolean;disabled:boolean;returnToGrid:()=>void
  }=$props()
  const sources=projectSources()
  let rows=$derived(draft.structured.rows ?? []),cols=$derived(draft.structured.columns ?? [])
  let labels=$derived(rowLabels(rows))
  let col=$derived(cols.find(c=>c.id===colId)),row=$derived(rows.find(r=>r.id===rowId))
  let titleField=$state<HTMLInputElement>(),columnField=$state<HTMLInputElement>()
  let remove=$state<{id:string;column:boolean;revision:number}>()
  let conversion=$state<{id:string;type:CellKind;revision:number}>()
  let preview=$derived(col && conversion?.id===col.id ? conversionPreview(rows,col,conversion.type,sources.choices(),draft.saved.rows) : [])
  export function cancelReview(){
    const reviewing=!!(remove || conversion)
    remove=undefined;conversion=undefined
    return reviewing
  }
  export async function activate(column:boolean){
    if(disabled)return
    cancelReview()
    open=true
    await tick()
    if(open && !disabled)(column?columnField:titleField)?.focus()
  }
  export function closeOptions(){
    if(!open)return false
    open=false
    cancelReview()
    returnToGrid()
    return true
  }
  $effect(()=>{
    if(remove && (!open || remove.revision!==draft.revision || remove.id!==(remove.column?colId:rowId)))remove=undefined
    if(conversion && (!open || conversion.revision!==draft.revision || conversion.id!==colId))conversion=undefined
  })
  function move(isColumn:boolean,step:number){
    if(isColumn){const i=cols.findIndex(c=>c.id===colId);draft.structured.columns=reorder(cols,i,i+step)}
    else {const i=rows.findIndex(r=>r.id===rowId);draft.structured.rows=reorder(rows,i,i+step)}
  }
  function confirmRemoval(){
    if(!remove || remove.revision!==draft.revision)return
    const id=remove.id
    if(remove.column){
      if(cols.some(c=>c.entityColumnId===id))return
      draft.structured.columns=cols.filter(c=>c.id!==id)
      for(const r of rows)delete r.cells[id]
      if(draft.structured.sort?.columnId===id)delete draft.structured.sort
      if(draft.structured.filter?.columnId===id)delete draft.structured.filter
      draft.convertedColumns=draft.convertedColumns.filter(c=>c!==id);colId=''
    }else {draft.structured.rows=rows.filter(r=>r.id!==id);rowId=''}
    cancelReview()
  }
  function changeType(){
    if(!col || !conversion || conversion.id!==col.id || conversion.revision!==draft.revision || preview.some(p=>!p.valid))return
    if(cols.some(c=>c.entityColumnId===colId))return
    const converted=new Map(preview.map(p=>[p.rowId,p.after]))
    for(const r of rows)if(converted.has(r.id))r.cells[col.id]=converted.get(r.id)!
    col.type=conversion.type;delete col.entityColumnId;delete col.attributeId
    draft.convertedColumns=[...new Set([...draft.convertedColumns,col.id])]
    cancelReview()
  }
  function sort(id:string){if(id)draft.structured.sort={columnId:id,descending:false};else delete draft.structured.sort}
  function filter(id:string){if(id)draft.structured.filter={columnId:id,text:''};else delete draft.structured.filter}
</script>
<details class="panel" id={'table-settings-'+draft.elementId} bind:open>
  <summary>Table options</summary>
  <fieldset {disabled}><legend>{draft.structured.title}</legend>
    <label>Table name <input bind:this={titleField} data-role={'table-title-'+draft.elementId} bind:value={draft.structured.title}/></label>
    <label>Column <select value={colId} onchange={e=>{colId=e.currentTarget.value;cancelReview()}}><option value="">Choose</option>
      {#each cols as c,i (c.id)}<option value={c.id}>{i+1}. {c.name}</option>{/each}
    </select></label>
    {#if col}
      <label>Column name <input bind:this={columnField} data-role={'column-name-'+col.id} bind:value={col.name}/></label>
      <label>Type <select value={conversion?.type ?? col.type} disabled={cols.some(c=>c.entityColumnId===colId)}
        onchange={e=>{const type=e.currentTarget.value as CellKind;conversion=type===col?.type?undefined:{id:colId,type,revision:draft.revision}}}>
        {#each cellKinds as kind}<option value={kind}>{kind}</option>{/each}
      </select></label>
      {#if conversion}
        <div role="group" aria-label="Conversion preview"><b>{col.type} → {conversion.type}</b>
          {#each preview as p (p.rowId)}<div>Row {labels.get(p.rowId)}: {p.before} → {p.valid?p.after:'Cannot convert · apply corrected source values first'}</div>{/each}
          <button onclick={cancelReview}>Keep type</button><button disabled={preview.some(p=>!p.valid)} onclick={changeType}>Confirm type change</button>
        </div>
      {/if}
      {#if col.type==='projection'}
        <label>Entity column <select bind:value={col.entityColumnId}><option value="">Choose</option>
          {#each cols.filter(c=>c.type==='entity') as c}<option value={c.id}>{c.name}</option>{/each}</select></label>
        <label>Schema attribute <select bind:value={col.attributeId}><option value="">Choose</option>
          {#each (sources.all?.() ?? []).filter(s=>s.kind==='schema') as schema}<option value={schema.id}>{sources.all?.()?.find(s=>s.id===schema.parentId)?.name} · {schema.name}</option>{/each}
        </select></label>
      {/if}
      <button disabled={col===cols[0]} onclick={()=>move(true,-1)}>Move column left</button>
      <button disabled={col===cols.at(-1)} onclick={()=>move(true,1)}>Move column right</button>
      <button disabled={cols.some(c=>c.entityColumnId===colId)} onclick={()=>remove={id:colId,column:true,revision:draft.revision}}>Remove column…</button>
    {/if}
    <label>Row <select value={rowId} onchange={e=>{rowId=e.currentTarget.value;cancelReview()}}><option value="">Choose</option>
      {#each rows as r (r.id)}<option value={r.id}>{labels.get(r.id)}</option>{/each}</select></label>
    {#if row}
      <button disabled={row===rows[0]} onclick={()=>move(false,-1)}>Earlier in manual order</button>
      <button disabled={row===rows.at(-1)} onclick={()=>move(false,1)}>Later in manual order</button>
      <button onclick={()=>remove={id:rowId,column:false,revision:draft.revision}}>Remove row…</button>
    {/if}
    {#if remove}<div role="group" aria-label="Confirm removal">Remove {remove.column?'column '+col?.name:'row '+labels.get(remove.id)} and its values?
      <button onclick={cancelReview}>Keep</button><button onclick={confirmRemoval}>Confirm removal</button></div>{/if}
    <label>Sort <select value={draft.structured.sort?.columnId ?? ''} onchange={e=>sort(e.currentTarget.value)}><option value="">Manual order</option>
      {#each cols as c}<option value={c.id}>{c.name}</option>{/each}</select></label>
    {#if draft.structured.sort}<label><input type="checkbox" bind:checked={draft.structured.sort.descending}/> Descending</label>{/if}
    <label>Filter <select value={draft.structured.filter?.columnId ?? ''} onchange={e=>filter(e.currentTarget.value)}><option value="">All rows</option>
      {#each cols as c}<option value={c.id}>{c.name}</option>{/each}</select></label>
    {#if draft.structured.filter}<label>Contains <input data-role={'table-filter-'+draft.elementId} bind:value={draft.structured.filter.text}/></label>{/if}
    <button onclick={closeOptions}>Return to Table</button>
  </fieldset>
</details>
<style>
  .panel {margin:.5rem 0}.panel summary {cursor:pointer}
  fieldset {display:grid;min-width:0;gap:.3rem;margin:.3rem 0;padding:.4rem;border:1px solid var(--line)}
  label {display:grid;gap:.1rem}input,select,button {min-width:0;max-width:100%;box-sizing:border-box}
</style>
