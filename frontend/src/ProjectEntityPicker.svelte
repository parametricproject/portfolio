<script lang="ts">
  import {tick} from 'svelte'
  import QualifiedSourcePicker from './QualifiedSourcePicker.svelte'
  import type {QualifiedSource} from './qualified-source-contract'
  import {searchSources} from './api'
  import {projectSources} from './project-sources.svelte'

  let {label, onSelect, disabled=false, excludedIds=[], role}: {
    label:string; onSelect:(entity:QualifiedSource)=>void; disabled?:boolean; excludedIds?:string[]; role?:string
  } = $props()
  const sources = projectSources()
  let open = $state(false)
  let trigger: HTMLButtonElement
  let picker = $state<QualifiedSourcePicker>()
  async function toggle() {
    open = !open
    if (open) {
      await tick()
      picker?.focusSearch()
    }
  }
  function select(entity:QualifiedSource) {
    open = false
    trigger?.focus({preventScroll:true})
    onSelect(entity)
  }
</script>

<div data-entity-search={open || undefined}>
  <button type="button" data-search-toggle {disabled} data-role={role} bind:this={trigger} aria-expanded={open} onclick={toggle}>
    {open ? 'Close Entity search' : label}
  </button>
  {#if open}
    <QualifiedSourcePicker bind:this={picker} profileId={sources.profileId?.() ?? ''} search={searchSources}
      expired={()=>sources.expired?.()} {disabled} {excludedIds} {label} onSelect={select}
      domains={sources.all?.()?.filter(source=>source.kind==='domain')}/>
  {/if}
</div>
