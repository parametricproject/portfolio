<script lang="ts">
  import {browserUUID} from './browser-uuid.ts'
  import {tick,untrack} from 'svelte'
  import type {StructuredDraft} from './work-draft'
  import type {TableRow,TableColumn} from './focus-contract'
  import ProjectEntityPicker from './ProjectEntityPicker.svelte'
  import {projectSources} from './project-sources.svelte'
  import {tableReader,visibleRows,referenceIds,rowLabels,renameRow} from './structured-content'
  let {draft=$bindable(),rowId=$bindable(),colId=$bindable(),open,disabled,activateOptions,cancelReview}:{
    draft:StructuredDraft;rowId:string;colId:string;open:boolean;disabled:boolean
    activateOptions:(column:boolean)=>void;cancelReview:()=>void
  }=$props()
  const sources=projectSources()
  let rows=$derived(draft.structured.rows ?? []),cols=$derived(draft.structured.columns ?? [])
  let labels=$derived(rowLabels(rows))
  let col=$derived(cols.find(c=>c.id===colId)),row=$derived(rows.find(r=>r.id===rowId))
  let read=$derived(tableReader(draft.structured,sources.all?.(),sources.resolved()))
  let visible=$derived(visibleRows(draft.structured,read))
  let pinned=$derived(row && !visible.some(r=>r.id===row?.id)?row:undefined)
  let editingRow=$state('')
  let invoker:HTMLButtonElement|undefined
  let optionsControl=$state<HTMLButtonElement>()
  export function focusField(){
    const r=row ?? visible[0], c=col && col.type!=='projection' ? col : cols.find(c=>c.type!=='projection')
    if(r && c)void selectCell(r.id,c.id)
    else optionsControl?.focus({preventScroll:true})
  }
  function showOptions(control:HTMLButtonElement,column=false){
    invoker=control
    activateOptions(column)
  }
  export function returnFromOptions(){
    if(!disabled)(invoker?.isConnected ? invoker : optionsControl)?.focus()
  }
  $effect(()=>{const ids=referenceIds(draft.structured);return untrack(()=>sources.observe(ids))})
  async function selectCell(r:string,c:string){
    rowId=r;colId=c;editingRow='';cancelReview()
    await tick()
    if(!disabled)document.querySelector<HTMLElement>('[data-role="cell-'+r+'-'+c+'"]')?.focus()
  }
  async function editRowName(id:string){
    rowId=id;editingRow=id
    cancelReview()
    await tick()
    if(!disabled)document.querySelector<HTMLInputElement>('[data-role="row-name-'+id+'"]')?.focus()
  }
  function addColumn(control:HTMLButtonElement){
    const id=browserUUID()
    draft.structured.columns=[...cols,{id,name:'Column '+(cols.length+1),type:'text'}]
    colId=id;showOptions(control,true)
  }
  function addRow(){
    const id=browserUUID()
    draft.structured.rows=[...rows,{id,cells:{}}]
    void selectCell(id,col?.id ?? cols[0]?.id ?? '')
  }
  function setCell(r:TableRow,c:TableColumn,value:string){
    if(c.type==='projection')return
    if(value==='')delete r.cells[c.id]
    else r.cells[c.id]=value
  }
</script>
<fieldset class="sheet" {disabled}><legend>{draft.structured.title}</legend>
  <div class="toolbar"><button bind:this={optionsControl} data-role={'table-options-'+draft.elementId}
    aria-controls={'table-settings-'+draft.elementId} aria-expanded={open} onclick={e=>showOptions(e.currentTarget)}>Table options</button>
    <button onclick={e=>addColumn(e.currentTarget)}>Add column</button><button onclick={addRow}>Add row</button></div>
  {#if pinned}<p>Selected row is outside the filter.</p>{/if}
  <table><thead><tr><th scope="col">Row</th>{#each cols as c (c.id)}<th scope="col"><button aria-controls={'table-settings-'+draft.elementId} onclick={e=>{colId=c.id;showOptions(e.currentTarget,true)}} aria-label={'Options for '+c.name}>{c.name}</button></th>{/each}</tr></thead>
    <tbody>{#each pinned ? [...visible,pinned] : visible as r (r.id)}<tr>
      <th scope="row">
        {#if rowId===r.id && editingRow===r.id}
          <input aria-label="Row name" data-role={'row-name-'+r.id} value={r.name ?? ''} placeholder={labels.get(r.id)}
            oninput={e=>renameRow(r,e.currentTarget.value)}/>
        {:else}<button aria-label={'Rename row '+labels.get(r.id)} onclick={()=>editRowName(r.id)}>{labels.get(r.id)}</button>{/if}
      </th>{#each cols as c (c.id)}<td>
      {#if rowId===r.id && colId===c.id && c.type!=='projection'}
        {#if c.type==='entity'}
          <span>{read(r,c).label}</span>
          <ProjectEntityPicker label={'Choose Entity for '+c.name} role={'cell-'+r.id+'-'+c.id} {disabled} onSelect={entity=>setCell(r,c,entity.id)}/>
          {#if r.cells[c.id]}<button type="button" onclick={()=>setCell(r,c,'')}>Clear reference</button>{/if}
        {:else if c.type==='file' || c.type==='boolean'}
          <select aria-label={c.name} data-role={'cell-'+r.id+'-'+c.id} value={r.cells[c.id] ?? ''} onchange={e=>setCell(r,c,e.currentTarget.value)}>
            <option value="">Empty</option>
            {#if c.type==='boolean'}<option value="true">true</option><option value="false">false</option>
            {:else}
              {#if r.cells[c.id] && !sources.choices().some(s=>s.id===r.cells[c.id])}<option value={r.cells[c.id]}>{read(r,c).label}</option>{/if}
              {#each sources.choices().filter(s=>s.kind===c.type) as source}<option value={source.id}>{sources.option(source)}</option>{/each}
            {/if}
          </select>
        {:else}
          <input aria-label={c.name} type={c.type==='date'?'date':'text'} data-role={'cell-'+r.id+'-'+c.id} value={r.cells[c.id] ?? ''}
            oninput={e=>setCell(r,c,e.currentTarget.value)}/>
        {/if}
      {:else if c.type==='projection'}<span aria-label={c.name+' (read-only)'}>{read(r,c).label}</span>
      {:else}<button aria-label={'Edit '+c.name+', row '+labels.get(r.id)} onclick={()=>selectCell(r.id,c.id)}>{read(r,c).label}</button>{/if}
    </td>{/each}</tr>{/each}</tbody>
  </table>
</fieldset>
<style>
  .toolbar {display:flex;flex-wrap:wrap;align-items:center;gap:.2rem}
  .sheet {border:0;margin:0;padding:.4rem;min-width:0}table {border-collapse:collapse}
  th,td {padding:.2rem;border:1px solid var(--line);text-align:left}input,select {max-width:100%;box-sizing:border-box}
  td button {min-width:3rem;min-height:1.5rem}
  td input,td select {min-width:6rem}button {margin:.1rem}
</style>
