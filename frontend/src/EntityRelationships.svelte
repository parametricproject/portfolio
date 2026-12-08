<script lang="ts">
  import {onMount, tick, untrack} from 'svelte'
  import {NativeDraftEditor} from './native-draft-editor.svelte'
  import NativeDraftControls from './NativeDraftControls.svelte'
  import QualifiedSourcePicker, {
    type QualifiedSource, type QualifiedSourceQuery, type QualifiedSourceResults,
  } from './QualifiedSourcePicker.svelte'
  import type {EntityRelationship, RelationshipChange} from './slice-h-types'
  import {sourceFailure} from './source-errors'

  let {profileId, entityId, sources, disabled, expired, search, list, change, refreshSources}: {
    profileId: string
    entityId: string
    sources: readonly QualifiedSource[]
    disabled: boolean
    expired: () => void
    search: (query: QualifiedSourceQuery) => Promise<QualifiedSourceResults>
    list: (entityId: string, offset: number, limit: number) => Promise<{items: EntityRelationship[]; more?: boolean}>
    change: (command: RelationshipChange) => Promise<unknown>
    refreshSources: () => Promise<void>
  } = $props()

  const id = $props.id()
  const limit = 32
  let rows = $state<EntityRelationship[]>([])
  let offset = $state(0)
  let more = $state(false)
  let loading = $state(false)
  let writing = $state(false)
  let failedRefresh = $state(false)
  let error = $state('')
  let notice = $state('')
  let draft = $state<{action: 'create' | 'update' | 'delete'; edge?: EntityRelationship; target?: QualifiedSource; name: string}>()
  let nameInput = $state<HTMLInputElement>()
  let picker = $state<QualifiedSourcePicker>()
  let invoker: HTMLElement | undefined
  let heading: HTMLHeadingElement
  let live = true
  let sequence = 0
  let registry = $derived(new Map(sources.map(source => [source.id, source])))
  let entity = $derived(registry.get(entityId))
  let domains = $derived(sources.filter(source => source.kind === 'domain'))
  let locked = $derived(disabled || loading || writing)
  let currentEdge = $derived(rows.find(edge => edge.id === draft?.edge?.id))
  let draftStale = $derived(!!draft?.edge && draft.edge.revision !== currentEdge?.revision)
  let draftTarget = $derived(draft?.target && registry.get(draft.target.id))
  let targetStale = $derived(!!draft?.target && (!draftTarget || draft.target.revision < draftTarget.revision))
  const retained=new NativeDraftEditor()
  function fields(){return {name:draft?.name ?? '',targetId:draft?.target?.id ?? ''}}
  $effect(()=>{
    const input=fields()
    if(draft && draft.action!=='delete' && retained.ready && !retained.candidate)untrack(()=>retained.capture(input))
  })

  onMount(() => {
    function changed() {
      if (!writing) void refreshAfterChange()
    }
    window.addEventListener('portfolio-sources-changed', changed)
    void load(0)
    return () => {
      live = false
      retained.detach()
      sequence++
      window.removeEventListener('portfolio-sources-changed', changed)
    }
  })

  export function focusHeading() {
    heading?.focus()
  }

  export function canLeave() {
    return !writing && (!draft || (window.confirm('Discard this relationship draft?') && retained.clearWritten()))
  }

  function title(source: QualifiedSource | undefined, missing = false) {
    if (missing || !source) return 'Unavailable Entity'
    return source.qualifiedId ? source.name + ' · ' + source.qualifiedId : source.name
  }

  function fail(err: unknown) {
    const failure = sourceFailure(err)
    error = failure.message
    if (failure.expired) expired()
    return failure.reload
  }

  async function refreshAfterChange() {
    sequence++
    loading = true
    try {
      await refreshSources()
    } finally {
      if (live) await load(offset)
    }
  }

  async function load(next: number) {
    const request = ++sequence
    const owner = profileId
    const subject = entityId
    const current = () => live && sequence === request && profileId === owner && entityId === subject
    loading = true
    error = ''
    failedRefresh = false
    try {
      const result = await list(subject, next, limit)
      if (!current()) return
      if (next > 0 && result.items.length === 0) {
        await load(next - limit)
        return
      }
      rows = result.items
      offset = next
      more = result.more ?? result.items.length === limit
    } catch (err) {
      if (!current()) return
      failedRefresh = true
      fail(err)
    } finally {
      if (current()) loading = false
    }
  }

  async function edit(action: 'create' | 'update' | 'delete', button: HTMLElement, edge: EntityRelationship | undefined = undefined) {
    invoker = button
    draft = {action, edge, name: action === 'update' ? edge?.name ?? '' : ''}
    if(action!=='delete')void retained.begin('relationship-'+action,edge?.id ?? entityId,edge?.revision ?? entity?.revision ?? 0,fields())
    notice = ''
    error = ''
    await tick()
    if (action === 'create') picker?.focusSearch()
    else if (action === 'update') nameInput?.focus()
    else heading?.focus()
  }

  async function finish() {
    retained.detach()
    draft = undefined
    await tick()
    if (invoker?.isConnected) invoker.focus()
    else heading?.focus()
  }

  function selected(target: QualifiedSource) {
    if (!draft || draft.action !== 'create') return
    draft.target = target
    void tick().then(() => nameInput?.focus())
  }

  function command(): RelationshipChange | undefined {
    if (!draft || draftStale || targetStale || failedRefresh) return
    const {action, edge, target, name} = draft
    if (action === 'delete' && edge) return {action, id: edge.id, revision: edge.revision}
    if (!name.trim()) return
    if (action === 'create' && entity && target && target.id !== entity.id) {
      return {action, sourceId: entity.id, targetId: target.id, sourceRevision: entity.revision, targetRevision: target.revision, name}
    }
    if (action === 'update' && edge && !edge.sourceMissing && !edge.targetMissing) {
      const source = registry.get(edge.sourceId)
      const target = registry.get(edge.targetId)
      if (source && target) return {action, id: edge.id, revision: edge.revision, sourceRevision: source.revision, targetRevision: target.revision, name}
    }
  }

  async function save(event: SubmitEvent) {
    event.preventDefault()
    const input = command()
    if (locked || !input || retained.checking || retained.candidate) return
    writing = true
    error = ''
    const submitted=input.action==='delete'?undefined:retained.submitting(fields())
    try {
      await change(input)
      if(submitted)retained.clearWritten(submitted)
      if (!live) return
      notice = input.action === 'delete' ? 'Relationship removed.' : 'Relationship saved.'
      window.dispatchEvent(new Event('portfolio-sources-changed'))
      await load(offset)
      if (live) await finish()
    } catch (err) {
      if (!live) return
      if (fail(err)) {
        await refreshAfterChange()
        if (live && !failedRefresh) error = 'The relationship or an endpoint changed. Review the current details before retrying.'
      }
    } finally {
      writing = false
    }
  }
</script>

<section aria-labelledby={id + '-heading'}>
  <h3 id={id + '-heading'} tabindex="-1" bind:this={heading}>Relationships · {title(entity)}</h3>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if loading}<p role="status">Loading relationships…</p>{/if}
  <button disabled={locked} onclick={refreshAfterChange}>Refresh relationships</button>
  <button disabled={locked || !entity || !!draft || failedRefresh} onclick={event => edit('create', event.currentTarget)}>New outgoing relationship</button>
  {#if draft}
    {#if draft.action === 'create'}
      {#if draft.target}
        <p>Target · {title(draftTarget ?? draft.target)}</p>
        <button disabled={locked} onclick={() => { if (draft) draft.target = undefined; void tick().then(() => picker?.focusSearch()) }}>Choose a different target</button>
        {#if targetStale && draftTarget}
          <button disabled={locked} onclick={() => { if (draft) draft.target = draftTarget }}>Use current target revision</button>
        {:else if targetStale}
          <p role="status">This target is unavailable. Choose another Entity.</p>
        {/if}
      {:else}
        <QualifiedSourcePicker bind:this={picker} {profileId} {search} {expired} {domains}
          disabled={locked} excludedIds={[entityId]} label="Choose a relationship target" onSelect={selected} />
      {/if}
    {/if}
    <form onsubmit={save}>
      {#if draftStale}
        {#if currentEdge}
          <p role="status">Current relationship name · {currentEdge.name}</p>
          <button type="button" disabled={locked} onclick={() => { if (draft) draft.edge = currentEdge }}>Use current revision</button>
        {:else}<p role="status">This relationship is no longer on the current page.</p>{/if}
      {/if}
      {#if draft.action === 'delete'}
        <p>Remove “{draft.edge?.name}”?</p>
      {:else}
        <label>Relationship name <input bind:this={nameInput} bind:value={draft.name} required readonly={locked} /></label>
      {/if}
      {#if draft.action!=='delete'}
        <NativeDraftControls draft={retained} revision={currentEdge?.revision ?? entity?.revision ?? 0}
          busy={locked} targetAvailable={!draftStale && !!entity} apply={input=>{
            if(!draft)return
            if(typeof input.name==='string')draft.name=input.name
            if(draft.action==='create' && typeof input.targetId==='string'){
              const source=registry.get(input.targetId)
              draft.target=source?.kind==='entity' && source.id!==entityId?source:undefined
            }
          }}/>
      {/if}
      <button disabled={locked || retained.checking || !!retained.candidate || !command()}>{draft.action === 'delete' ? 'Confirm removal' : 'Save relationship'}</button>
      <button type="button" disabled={locked} onclick={()=>{if(retained.clearWritten())void finish()}}>Cancel</button>
    </form>
  {/if}
  {#if rows.length}
    <ul>
      {#each rows as edge (edge.id)}
        <li>
          <div>
            <strong>{edge.name}</strong>
            <span>{edge.sourceId === entityId ? 'Outgoing to ' + title(registry.get(edge.targetId), edge.targetMissing)
              : 'Incoming from ' + title(registry.get(edge.sourceId), edge.sourceMissing)}</span>
          </div>
          <button disabled={locked || !!draft || failedRefresh || edge.sourceMissing || edge.targetMissing}
            aria-label={'Rename relationship ' + edge.name} onclick={event => edit('update', event.currentTarget, edge)}>Rename</button>
          <button disabled={locked || !!draft || failedRefresh} aria-label={'Remove relationship ' + edge.name}
            onclick={event => edit('delete', event.currentTarget, edge)}>Remove…</button>
        </li>
      {/each}
    </ul>
  {:else if !loading && !failedRefresh}
    <p>No relationships.</p>
  {/if}
  {#if offset || more}
    <button disabled={locked || !!draft || !offset} onclick={() => load(offset - limit)}>Previous relationships</button>
    <button disabled={locked || !!draft || !more} onclick={() => load(offset + limit)}>Next relationships</button>
  {/if}
</section>

<style>
  form { display: grid; gap: .45rem; justify-items: start; margin-block: .75rem; }
  form input { display: block; max-width: 100%; font: inherit; }
  ul { list-style: none; padding: 0; }
  li { display: flex; align-items: center; flex-wrap: wrap; gap: .45rem; padding: .5rem 0; border-top: 1px solid var(--line); }
  li div { flex: 1 1 12rem; min-width: 0; overflow-wrap: anywhere; }
  li span { display: block; }
</style>
