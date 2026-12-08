<script lang="ts">
  // SPDX-License-Identifier: Apache-2.0
  import {tick} from 'svelte'
  import type {NativeDraftEditor} from './native-draft-editor.svelte'
  import type {DraftFields,NativeDraftRecord} from './native-drafts'

  let {draft, revision, busy, targetAvailable = true, apply}: {
    draft: NativeDraftEditor
    revision: number
    busy: boolean
    targetAvailable?: boolean
    apply: (input: DraftFields) => void
  } = $props()
  let reviewed = $state.raw<NativeDraftRecord>()
  let useButton=$state<HTMLButtonElement>()
  async function review() {
    const candidate=draft.candidate
    if(candidate && await draft.canPreview(candidate)){
      reviewed=candidate
      await tick()
      useButton?.focus()
    }
  }
  async function restoreFocus(button:HTMLButtonElement,action:()=>Promise<void>){
    const form=button.form
    await action()
    if(!draft.candidate){
      await tick()
      form?.querySelector<HTMLElement>('input:not([type=hidden]):enabled,textarea:enabled,select:enabled')?.focus()
    }
  }
</script>

{#if draft.candidate}
  <p role="status">This editor has retained input.</p>
  {#if reviewed===draft.candidate}
    <p>Compare these changes with the current editor. Recovery replaces the values in the fields listed below.</p>
    <dl>
      {#each Object.entries(draft.candidate.fields) as [field, value]}
        <dt>{field}</dt><dd>{Array.isArray(value) ? value.join(', ') : value}</dd>
      {/each}
    </dl>
    <button type="button" bind:this={useButton} disabled={busy || draft.checking || !targetAvailable}
      onclick={event=>{
        const record=draft.candidate
        if(record)void restoreFocus(event.currentTarget,()=>draft.recover(record,revision,targetAvailable,true,apply))
      }}>Use retained changes</button>
  {:else}
    <button type="button" disabled={busy || draft.checking} onclick={review}>Review retained draft…</button>
  {/if}
  <button type="button" disabled={busy || draft.checking}
    onclick={event=>restoreFocus(event.currentTarget,()=>draft.discardCandidate())}>Discard retained draft</button>
{/if}
{#if draft.uncertain && !busy}<p role="status">Check the saved content before retrying. An earlier submission may have succeeded.</p>{/if}
{#if draft.notice}<p role="status">{draft.notice}</p>{/if}

<style>
  dl {margin-block:.4rem;overflow-wrap:anywhere}
  dd {white-space:pre-wrap;margin-inline-start:1rem}
</style>
