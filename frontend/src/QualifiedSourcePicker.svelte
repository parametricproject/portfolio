<script module lang="ts">
  export type {QualifiedSource, QualifiedSourceQuery, QualifiedSourceResults} from './qualified-source-contract'
</script>

<script lang="ts">
  import {onMount, tick} from 'svelte'
  import type {AttributeType} from './focus-contract'
  import type {QualifiedSource, QualifiedSourceQuery, QualifiedSourceResults} from './qualified-source-contract'
  import type {ManagedSourceQuery} from './slice-h-types'
  import {sourceFailure} from './source-errors'

  let {
    profileId, search, expired, onSelect, disabled = false, label = 'Find an Entity',
    domains = [], excludedIds = [], managedSearch, managedPath,
  }: {
    profileId: string
    search: (query: QualifiedSourceQuery) => Promise<QualifiedSourceResults>
    expired: () => void
    onSelect: (source: QualifiedSource) => void
    disabled?: boolean
    label?: string
    domains?: readonly QualifiedSource[]
    excludedIds?: readonly string[]
    managedSearch?: (query: ManagedSourceQuery) => Promise<QualifiedSourceResults>
    managedPath?: (source: QualifiedSource) => string
  } = $props()

  const pageSize = 32
  const types: AttributeType[] = ['text', 'integer', 'decimal', 'date', 'boolean']
  const id = $props.id()
  let text = $state('')
  let exact = $state(false)
  let domainId = $state('')
  let attributeName = $state('')
  let valueType = $state<AttributeType>('text')
  let value = $state('')
  let page = $state<{query: QualifiedSourceQuery; results: QualifiedSourceResults; owner: string}>()
  let pending = $state(false)
  let error = $state('')
  let queryInput: HTMLInputElement
  let resultsHeading = $state<HTMLHeadingElement>()
  let request = 0
  let live = true
  let visiblePage = $derived(page?.owner === profileId ? page : undefined)
  let items = $derived(visiblePage?.results.items.filter(item => !excludedIds.includes(item.id)) ?? [])

  onMount(() => {
    window.addEventListener('portfolio-sources-changed', invalidate)
    return () => {
      live = false
      invalidate()
      window.removeEventListener('portfolio-sources-changed', invalidate)
    }
  })

  $effect(() => {
    // A profile can change while an authenticated search is in flight.
    void profileId
    invalidate()
  })

  export function focusSearch() {
    queryInput?.focus()
  }

  function invalidate() {
    request++
    page = undefined
    pending = false
    error = ''
  }

  async function load(query: QualifiedSourceQuery, focusResults = false) {
    if (disabled || !profileId) return
    const sequence = ++request
    const owner = profileId
    page = undefined
    pending = true
    error = ''
    const current = () => live && sequence === request && profileId === owner
    try {
      const results = await (managedSearch
        ? managedSearch({kind: 'managed', text: query.text, offset: query.offset, limit: query.limit})
        : search(query))
      if (!current()) return
      page = {query, results, owner}
      if (focusResults) {
        await tick()
        if (current()) resultsHeading?.focus()
      }
    } catch (err) {
      if (!current()) return
      const failure = sourceFailure(err)
      error = failure.message
      if (failure.expired) expired()
    } finally {
      if (current()) pending = false
    }
  }

  function submit() {
    if (pending || disabled) return
    const term = text.trim()
    const attribute = attributeName.trim()
    if (exact && !term) {
      error = 'Enter a qualified ID.'
      return
    }
    void load({
      kind: 'entity', offset: 0, limit: pageSize,
      ...(term ? exact ? {qualifiedId: term} : {text: term} : {}),
      ...(domainId ? {domainId} : {}),
      ...(attribute ? {attributeName: attribute, valueType, value} : {}),
    })
  }

  function searchKey(event: KeyboardEvent) {
    if (event.key !== 'Enter' || event.isComposing || event.keyCode === 229) return
    event.preventDefault()
    event.stopPropagation()
    if (!event.repeat) submit()
  }

  function move(offset: number) {
    if (visiblePage) void load({...visiblePage.query, offset}, true)
  }

  function select(source: QualifiedSource) {
    if (!disabled && visiblePage && items.some(item => item.id === source.id)) onSelect(source)
  }
</script>

<section class="qualified-picker" aria-labelledby={id + '-title'}>
  <h3 id={id + '-title'}>{label}</h3>
  <div class="query" oninput={invalidate} onchange={invalidate}>
    <label>{managedSearch ? 'Filename or folder name' : exact ? 'Qualified ID' : 'Name, alias or qualified ID'}
      <input bind:this={queryInput} bind:value={text} {disabled} maxlength="512" onkeydown={searchKey} />
    </label>
    {#if !managedSearch}
    <label class="check"><input type="checkbox" bind:checked={exact} {disabled} /> Exact qualified ID</label>
    {#if domains.length || domainId}
      <label>Domain
        <select bind:value={domainId} {disabled}>
          <option value="">All domains</option>
          {#if domainId && !domains.some(domain => domain.id === domainId)}
            <option value={domainId}>Unavailable domain</option>
          {/if}
          {#each domains as domain (domain.id)}
            <option value={domain.id}>{domain.name}{domain.key ? ' · ' + domain.key : ''}</option>
          {/each}
        </select>
      </label>
    {/if}
    <details>
      <summary>Filter by attribute</summary>
      <label>Attribute name <input bind:value={attributeName} {disabled} onkeydown={searchKey} /></label>
      <label>Value type
        <select bind:value={valueType} onchange={() => value = ''} {disabled}>
          {#each types as type}<option value={type}>{type}</option>{/each}
        </select>
      </label>
      {#if valueType === 'boolean'}
        <label>Exact value
          <select bind:value={value} {disabled}>
            <option value="">Choose a value</option>
            <option value="true">True</option>
            <option value="false">False</option>
          </select>
        </label>
      {:else}
        <label>Exact value
          <input type={valueType === 'date' ? 'date' : 'text'}
            inputmode={valueType === 'integer' ? 'numeric' : valueType === 'decimal' ? 'decimal' : undefined}
            bind:value={value} {disabled} onkeydown={searchKey} />
        </label>
      {/if}
    </details>
    {/if}
    <button type="button" disabled={disabled || pending || !profileId} onclick={submit}>Search</button>
  </div>
  {#if pending}<p role="status">{managedSearch ? 'Searching managed items…' : 'Searching Entities…'}</p>{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if visiblePage}
    <h4 bind:this={resultsHeading} tabindex="-1">Search results</h4>
    {#if visiblePage.results.ambiguous}<p>Several Entities match. Choose by qualified ID.</p>{/if}
    {#if items.length}
      <ul>
        {#each items as source (source.id)}
          <li>
            <button type="button" {disabled} onclick={() => select(source)}>
              {source.name}{source.qualifiedId ? ' · ' + source.qualifiedId : managedSearch ? ' · ' + (source.kind === 'folder' ? 'Folder' : 'File') : ''}
              {#if managedSearch && managedPath}<small>{managedPath(source)}</small>{/if}
            </button>
            {#if source.aliases?.length}<small>{source.aliases.join(', ')}</small>
            {:else if source.alias}<small>{source.alias}</small>{/if}
          </li>
        {/each}
      </ul>
    {:else}
      <p role="status">{managedSearch ? 'No matching managed items on this page.' : 'No selectable Entities on this page.'}</p>
    {/if}
    {#if visiblePage.query.offset || visiblePage.results.more}
      <div class="pages">
        <button type="button" disabled={disabled || !visiblePage.query.offset}
          onclick={() => move(visiblePage!.query.offset - pageSize)}>Previous</button>
        <button type="button" disabled={disabled || !visiblePage.results.more}
          onclick={() => move(visiblePage!.query.offset + pageSize)}>Next</button>
      </div>
    {/if}
  {/if}
</section>

<style>
  .query, ul { display: grid; gap: .45rem; }
  label, small { display: block; overflow-wrap: anywhere; }
  input:not([type=checkbox]), select { display: block; width: 100%; font: inherit; }
  button { justify-self: start; max-width: 100%; overflow-wrap: anywhere; }
  ul { padding: 0; list-style: none; }
  details > label { margin-top: .35rem; }
  .pages { display: flex; flex-wrap: wrap; gap: .45rem; }
</style>
