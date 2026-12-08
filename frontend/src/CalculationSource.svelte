<script lang="ts">
  import type {SourceChoice} from './calculation-draft'
  import type {NativeElement,NativeSource} from './focus-contract'
  import type {SourceBinding} from './calculation-contract'
  import {projectSources} from './project-sources.svelte'
  import ProjectEntityPicker from './ProjectEntityPicker.svelte'
  import {columnName} from './sheet-grid'
  import {elementCaption} from './work-draft'
  let {selection=$bindable(),elements,chart=false,scatter=false,exclude='',choose,disabled=false}:{selection?:SourceChoice;elements:NativeElement[];chart?:boolean;scatter?:boolean;exclude?:string;disabled?:boolean;choose:(source:SourceBinding,category?:string,label?:string,x?:SourceBinding)=>void}=$props()
  const sources=projectSources()
  let kind=$derived(selection?.kind ?? 'entity')
  let {elementId,attributeId,xAttributeId,columnId,category,entityId,xEntityId}=$derived(selection ?? {})
  function edit(fields:SourceChoice){selection={...selection,...fields}}
  function chooseTarget(id:string){
    const target=candidates.find(e=>e.id===id)
    const first=target && ('sheet' in target?target.sheet.rows[0]:'structured' in target?target.structured.rows?.[0]:undefined)
    edit({kind,elementId:id,rowId:first?.id,endRowId:first?.id,columnId:'',category:''})
  }
  let candidates=$derived(elements.filter(e=>e.id!==exclude && (kind==='sheet'?'sheet' in e:e.type==='wb03.table')))
  let target=$derived(candidates.find(e=>e.id===elementId))
  let catalog=$derived(sources.all?.() ?? sources.choices())
  function numeric(a:NativeSource|undefined){return a?.valueType==='integer' || a?.valueType==='decimal'}
  let attributes=$derived(catalog.filter(a=>a.kind==='attribute' && (!chart || numeric(a))))
  let cols=$derived(target && 'sheet' in target ? target.sheet.columns.map((c,i)=>({id:c.id,name:columnName(i),numeric:true})):
    target && 'structured' in target ? (target.structured.columns ?? []).filter(c=>chart || !['file','entity'].includes(c.type)).map(c=>({id:c.id,name:c.name,numeric:c.type==='integer' || c.type==='decimal' || c.type==='projection' && numeric(catalog.find(a=>a.id===c.attributeId))})):[])
  let axis=$derived(target && 'sheet' in target?target.sheet.rows:target && 'structured' in target?target.structured.rows ?? []:[])
  let row=$derived(axis.findIndex(r=>r.id===selection?.rowId)),end=$derived(axis.findIndex(r=>r.id===selection?.endRowId))
  let attr=$derived(attributes.find(a=>a.id===attributeId && a.parentId===entityId))
  let xAttr=$derived(attributes.find(a=>a.id===xAttributeId && a.parentId===xEntityId))
  function xBinding():SourceBinding|undefined{
    return scatter && kind==='entity' && xAttr?.parentId?{kind:'entity',entityId:xAttr.parentId,attributeId:xAttr.id}:undefined
  }
  function entityName(a:NativeSource){const owner=catalog.find(e=>e.id===a.parentId);return [owner?.alias || owner?.name,a.name].filter(Boolean).join(' · ')}
  function binding():SourceBinding|undefined{
    if(kind==='entity')return attr?.parentId && (!scatter || xBinding())?{kind,entityId:attr.parentId,attributeId:attr.id}:undefined
    if(!target || !cols.some(c=>c.id===columnId && (!chart || c.numeric)))return
    if(scatter && !cols.some(c=>c.id===category && c.numeric))return
    if(chart && kind==='table')return {kind,elementId:target.id,columnId}
    if(!axis[row] || chart && !axis[end])return
    return {kind,elementId:target.id,columnId,rowId:axis[row].id,...(chart?{endRowId:axis[end].id,endColumnId:columnId}:{})}
  }
</script>
<fieldset {disabled}><legend>{chart?'Link series':'Link formula source'}</legend>
  <label>Source <select value={kind} onchange={e=>edit({kind:e.currentTarget.value as SourceChoice['kind'],elementId:'',columnId:'',category:'',rowId:'',endRowId:''})}><option value="entity">Entity attribute</option><option value="sheet">Focus Spreadsheet</option><option value="table">Focus Table</option></select></label>
  {#if kind==='entity'}
    {#if scatter}
      <ProjectEntityPicker label="Choose X Entity" {disabled} onSelect={entity=>{edit({xEntityId:entity.id,xAttributeId:''})}}/>
      {#if xEntityId}<label>X attribute <select value={xAttributeId ?? ''} onchange={e=>edit({xAttributeId:e.currentTarget.value})}><option value="">Choose numeric X</option>
        {#each attributes.filter(a=>a.parentId===xEntityId) as a}<option value={a.id}>{entityName(a)}</option>{/each}
      </select></label>{/if}
    {/if}
    <ProjectEntityPicker label={scatter?'Choose Y Entity':'Choose Entity'} {disabled} onSelect={entity=>{edit({entityId:entity.id,attributeId:''})}}/>
    {#if entityId}<label>{scatter?'Y attribute':'Attribute'} <select value={attributeId ?? ''} onchange={e=>edit({attributeId:e.currentTarget.value})}><option value="">Choose attribute</option>
      {#each attributes.filter(a=>a.parentId===entityId) as a}<option value={a.id}>{entityName(a)}</option>{/each}
    </select></label>{/if}
  {:else}
    <label>Element <select value={elementId ?? ''} onchange={e=>chooseTarget(e.currentTarget.value)}><option value="">Choose Element</option>{#each candidates as e}<option value={e.id}>{elementCaption(e,elements.indexOf(e))}</option>{/each}</select></label>
    {#if target}
      <label>Value column <select value={columnId ?? ''} onchange={e=>edit({columnId:e.currentTarget.value})}><option value="">Choose column</option>{#each cols.filter(c=>!chart || c.numeric) as c}<option value={c.id}>{c.name}</option>{/each}</select></label>
      {#if !chart || kind==='sheet'}
        <label>Row <input type="number" min="1" max={axis.length} value={row>=0?row+1:''} oninput={e=>edit({rowId:axis[e.currentTarget.valueAsNumber-1]?.id})}/></label>
        {#if chart}<label>Through row <input type="number" min="1" max={axis.length} value={end>=0?end+1:''} oninput={e=>edit({endRowId:axis[e.currentTarget.valueAsNumber-1]?.id})}/></label>{/if}
      {:else}<small>Uses the Table’s saved sort and filter.</small>{/if}
      {#if chart}<label>{scatter?'Numeric X column':'Category column'} <select value={category ?? ''} onchange={e=>edit({category:e.currentTarget.value})}><option value="">{scatter?'Choose numeric X':'Row order'}</option>{#each cols.filter(c=>!scatter || c.numeric) as c}<option value={c.id}>{c.name}</option>{/each}</select></label>{/if}
    {/if}
  {/if}
  <button type="button" disabled={!binding()} onclick={()=>{const b=binding();if(b)choose(b,category || undefined,kind==='entity' && attr?entityName(attr):cols.find(c=>c.id===columnId)?.name,xBinding())}}>Use source</button>
</fieldset>
<style>fieldset{min-width:0;margin:.25rem 0;padding:.35rem;border:1px solid var(--line)}label{display:inline-flex;gap:.25rem;align-items:center;max-width:100%;margin:.15rem}select{max-width:12rem}input{width:4.5rem}</style>
