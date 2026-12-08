<script lang="ts">
  import {tick} from 'svelte'
  import SourceLinks from './SourceLinks.svelte'
  import type {LinkContext} from './api'

  let {context, ownerId, busy, expired, backBinding}: {
    context: LinkContext
    ownerId: string
    busy: boolean
    expired: () => void
    backBinding: string
  } = $props()
  let open = $state(false)
  let invoker: HTMLButtonElement

  async function finish() {
    open = false
    await tick()
    if (invoker?.isConnected) invoker.focus()
  }
</script>

<button bind:this={invoker} disabled={busy} aria-haspopup="dialog" onclick={() => open = true}>References…</button>
{#if open}<SourceLinks {context} {ownerId} {busy} {expired} {backBinding} {finish}/>{/if}
