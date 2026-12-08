<script lang="ts">
  import type {TextSpan} from './focus-contract'
  import {untrack} from 'svelte'
  import {projectSources} from './project-sources.svelte'
  import {textLines} from './text-format'
  let {body,spans=[]}:{body:string;spans?:TextSpan[]}=$props()
  const sources=projectSources()
  $effect(()=>{
    const ids=spans.flatMap(s=>s.reference ? [s.reference] : [])
    return untrack(()=>sources.observe(ids))
  })
  let lines=$derived(textLines(body,spans,sources.resolved()))
</script>

{#if !spans.length}{body}{:else}{#each lines as line}<span class="line" style:text-align={line.align}>{line.marker}{#each line.runs as run}<span
  class:reference={run.reference} style:font-weight={run.style.bold || run.style.heading ? 'bold' : undefined}
  style:font-style={run.style.italic?'italic':undefined} style:text-decoration={run.style.underline?'underline':undefined}
  style:font-size={run.style.size ? run.style.size+'px' : run.style.heading ? [0,2,1.5,1.17][run.style.heading]+'em' : undefined}
  style:color={run.style.color}>{run.text}</span>{/each}</span>{/each}{/if}
<style>
  .line {display:block;min-height:1em;white-space:pre-wrap;overflow-wrap:anywhere}
  .reference {background:var(--paper);border-bottom:1px dotted currentColor}
</style>
