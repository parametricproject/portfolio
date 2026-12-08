<script lang="ts">
  import type {NativeKind} from './focus-contract'
  import type {ChartContent} from './calculation-contract'
  import {newChart} from './calculation-draft'
  import CalculationChart from './CalculationChart.svelte'
  import GenesisVisual from './GenesisVisual.svelte'
  import type {VisualPlacement} from './visual-geometry'
  import TableSizePicker from './TableSizePicker.svelte'
  import {workbenchNames} from './work-draft'
  let {drawStyle=$bindable(),chartControls=$bindable(),chart=$bindable(newChart()),validity,body=$bindable(), placement=$bindable(), checking=$bindable(false), overlay=false, initialType=$bindable(), rowCount=$bindable(),columnCount=$bindable(), textChoice=$bindable(), keepButton=$bindable(),
    frozen, detached, busy, saving, prompt, notice, canCreate, submit, keepEditing, discard, closeDraft}: {
    drawStyle?:import('./focus-contract').DrawContent;chartControls?:import('./calculation-draft').ChartControls;chart?:ChartContent;validity?:(valid:boolean)=>void;body:string;checking?:boolean;placement?:VisualPlacement;overlay?:boolean; initialType?:NativeKind|'empty';rowCount:number;columnCount:number; textChoice?:HTMLButtonElement; keepButton?:HTMLButtonElement
    frozen:boolean; detached:boolean; busy:boolean; saving:boolean; prompt:boolean; notice:string; canCreate:boolean
    submit:()=>void; keepEditing:()=>void; discard:()=>void; closeDraft:()=>void
  }=$props()
  let visual=$state<GenesisVisual>()
  export function cancelGesture(){return !!visual?.cancelGesture()}
  const tools = ['wb01.kanban','wb02.chart','wb03.table','wb04.draw','wb05.spreadsheet','wb06.image','wb07.milestone','wb08.text','wb09.list'] as const
</script>

<svelte:element this={initialType==='wb02.chart'?'section':'form'} onsubmit={event => { event.preventDefault(); if (initialType!=='wb02.chart' && !prompt && canCreate && !busy) void submit() }}>
  <h2>Create Focus</h2>
  {#if initialType!=='empty'}
    <fieldset disabled={saving || frozen || detached || prompt}><legend>First Element</legend>
      {#each tools as tool}
        {#if tool==='wb08.text'}
          <button bind:this={textChoice} data-role="genesis-text" type="button" aria-pressed={initialType===tool} onclick={()=>initialType=tool}>Text</button>
        {:else}<button type="button" aria-pressed={initialType===tool} onclick={()=>initialType=tool}>{workbenchNames[tool]}</button>{/if}
      {/each}
    </fieldset>
  {/if}
  {#if initialType==='wb08.text'}<label>Text <textarea data-role="genesis-body" bind:value={body} readonly={saving || frozen || detached || prompt}></textarea></label>{/if}
  {#if (initialType==='wb04.draw' || initialType==='wb06.image') && !prompt}
    {#key initialType}<GenesisVisual bind:drawStyle bind:this={visual} kind={initialType} bind:checking bind:placement disabled={busy || saving || frozen || detached || overlay}/>{/key}
  {/if}
  {#if initialType==='wb02.chart' && !prompt}<CalculationChart bind:controls={chartControls} bind:chart editable genesis {validity} disabled={busy || saving || frozen || detached || overlay}/>{/if}
  {#if (initialType==='wb03.table' || initialType==='wb05.spreadsheet') && !prompt}
    <TableSizePicker sheet={initialType==='wb05.spreadsheet'} bind:rowCount bind:columnCount disabled={busy || saving || frozen || detached} choose={submit} label="Create Focus"/>
  {/if}
  {#if prompt}
    <div role="group" aria-label="Leave without creating this Focus?"><strong>Leave without creating this Focus?</strong>
      <button bind:this={keepButton} type="button" disabled={saving} onclick={keepEditing}>Keep editing</button>
      <button type="button" disabled={saving} onclick={discard}>Discard</button>
      <button type="button" disabled={!canCreate || saving} onclick={submit}>{frozen ? 'Retry creation' : 'Create'}</button>
    </div>
  {:else}
    {#if (initialType!=='wb03.table' && initialType!=='wb05.spreadsheet') || frozen}<button type={initialType==='wb02.chart'?'button':'submit'} onclick={()=>{if(initialType==='wb02.chart')void submit()}} disabled={busy || saving || !canCreate}>{frozen ? 'Retry creation' : 'Create'}</button>{/if}
    <button type="button" disabled={saving} onclick={closeDraft}>Cancel</button>
  {/if}
  <p role="status">{notice}</p>
</svelte:element>

<style>
  h2,p {margin:.3rem 0}
  label {display:flex;align-items:center;gap:.5rem;margin:.3rem 0}
  fieldset {margin:.5rem 0;border:1px solid var(--line)}
  button {margin:.15rem}
  button[aria-pressed=true] {outline:2px solid var(--accent)}
  textarea {width:min(32rem,60vw);min-height:3rem}
</style>
