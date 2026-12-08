<script lang="ts">
  import type {WorkElement,WorkContent} from './focus-contract'
  import WorkReferences from './WorkReferences.svelte'
  let {type,work,itemId=''}:{type:WorkElement['type'];work:WorkContent;itemId?:string}=$props()
</script>
<span class="title">{work.title}</span>
{#if type==='wb07.milestone'}
  <span class="state">{work.completed?'Complete':'Incomplete'}{work.date?' · '+work.date:''}{work.notify?' · Notification on':''}</span>
  <WorkReferences ids={work.references ?? []}/>
{:else}
  {#each work.items ?? [] as item}
    <span class="item" class:highlight={!!itemId && item.id===itemId} data-work-item={item.id}
      aria-current={itemId && item.id===itemId ? 'true':undefined}>
      <span aria-label={item.completed?'Complete':'Incomplete'}>{item.completed?'☑':'☐'}</span> {item.title}
      {#if item.date}<small>{item.date}{item.time?' '+item.time:''}{item.recurrence?' · '+item.recurrence:''}</small>{/if}
      <WorkReferences ids={item.references ?? []}/>
    </span>
  {/each}
{/if}
<style>
  .title,.state,.item {display:block}.title {font-weight:650}
  .state,small {font-size:.85em}.highlight {outline:2px solid var(--accent);outline-offset:-2px}
</style>
