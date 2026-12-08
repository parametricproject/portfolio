<script lang="ts">
  import type {SourceBinding} from './calculation-contract'
  import {projectSources} from './project-sources.svelte'

  let {binding}: {binding: SourceBinding} = $props()
  const sources = projectSources()
  let catalog = $derived(sources.all?.())
  let entity = $derived(catalog?.find(source => source.kind === 'entity' && source.id === binding.entityId))
  let attribute = $derived(catalog?.find(source => source.kind === 'attribute' && source.id === binding.attributeId && source.parentId === binding.entityId))
</script>

{#if entity && attribute}
  {entity.alias || entity.name} · {attribute.name}
{:else}
  <span>{catalog ? 'Missing Entity attribute' : 'Entity catalog unavailable'} · Entity {binding.entityId} · Attribute {binding.attributeId}</span>
{/if}
