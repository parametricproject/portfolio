<script lang="ts">
  import {untrack} from 'svelte'
  import type {StructuredContent} from './focus-contract'
  import {tableReader,visibleRows,referenceIds,rowLabels,type StructuredKind} from './structured-content'
  import {projectSources} from './project-sources.svelte'
  import WorkReferences from './WorkReferences.svelte'
  let {value,type}:{value:StructuredContent;type:StructuredKind}=$props()
  const sources=projectSources()
  $effect(()=>{const ids=referenceIds(value);return untrack(()=>sources.observe(ids))})
  let labels=$derived(rowLabels(value.rows ?? []))
  let read=$derived(tableReader(value,sources.all?.(),sources.resolved()))
</script>
<strong>{value.title}</strong>
{#if type==='wb01.kanban'}
  {#each value.cards ?? [] as card (card.id)}
    <span class="card" data-card-id={card.id}><b>{card.title}</b>{#if card.body}<span>{card.body}</span>{/if}<WorkReferences ids={card.references ?? []}/></span>
  {/each}
{:else}
  <span class="table" role="table" aria-label={value.title}>
    <span role="row"><b role="columnheader">Row</b>{#each value.columns ?? [] as col (col.id)}<b role="columnheader">{col.name}</b>{/each}</span>
    {#each visibleRows(value,read) as row (row.id)}
      <span role="row"><b role="rowheader">{labels.get(row.id)}</b>{#each value.columns ?? [] as col (col.id)}<span role="cell">{read(row,col).label}</span>{/each}</span>
    {/each}
  </span>
{/if}
<style>
  strong,.card,.card>span {display:block}.card {border-top:1px solid var(--line);padding:.3rem 0}
  .table {display:table;border-collapse:collapse}.table [role=row] {display:table-row}
  .table [role=cell],.table [role=rowheader],.table [role=columnheader] {display:table-cell;padding:.2rem .4rem;border-bottom:1px solid var(--line)}
</style>
