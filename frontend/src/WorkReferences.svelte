<script lang="ts">
  import {untrack} from 'svelte'
  import ProjectEntityPicker from './ProjectEntityPicker.svelte'
  import {projectSources} from './project-sources.svelte'
  import {referenceText} from './text-format'
  let {ids,files=false,change}:{ids:string[];files?:boolean;change?:(ids:string[])=>void}=$props()
  const sources=projectSources()
  let choice=$state('')
  let options=$derived(sources.choices().filter(s=>s.kind==='file' && !ids.includes(s.id)))
  $effect(()=>{const wanted=[...ids];return untrack(()=>sources.observe(wanted))})
</script>
{#each ids as id (id)}
  <span class="ref">{referenceText(sources.resolved().find(s=>s.id===id))}
    {#if change}<button type="button" aria-label="Remove reference" onclick={()=>change?.(ids.filter(current=>current!==id))}>×</button>{/if}
  </span>
{/each}
{#if change}
  <ProjectEntityPicker label="Add Entity reference" excludedIds={ids} onSelect={source=>change?.([...ids,source.id])}/>
  {#if files}<label>File reference <select bind:value={choice}><option value="">Choose source</option>
    {#each options as s (s.id)}<option value={s.id}>{sources.option(s)}</option>{/each}
  </select></label>
  <button type="button" disabled={!options.some(s=>s.id===choice)} onclick={()=>{change?.([...ids,choice]);choice=''}}>Add file reference</button>{/if}
{/if}
<style>
  .ref {display:inline-block;margin-right:.35rem;border-bottom:1px dotted currentColor;overflow-wrap:anywhere}
  select {max-width:100%}
</style>
