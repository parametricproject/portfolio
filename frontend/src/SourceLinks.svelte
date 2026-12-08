<script lang="ts">
  import {onMount, tick, untrack} from 'svelte'
  import {NativeDraftEditor} from './native-draft-editor.svelte'
  import NativeDraftControls from './NativeDraftControls.svelte'
  import {readProfile, readSources, resolveSources} from './api'
  import {isTextEntry, sourceDialogKey} from './navigation'
  import QualifiedSourcePicker, {type QualifiedSource} from './QualifiedSourcePicker.svelte'
  import ManagedSourceDetails from './ManagedSourceDetails.svelte'
  import {managedFolders} from './managed-folders'
  import {sourceFailure} from './source-errors'
  import {changeLink, listLinks, searchSources, type LinkContext, type LinkChange, type SourceLink} from './api'

  let {context, ownerId, busy, expired, backBinding, finish}: {
    context: LinkContext
    ownerId: string
    busy: boolean
    expired: () => void
    backBinding: string
    finish: () => void
  } = $props()

  const id = $props.id()
  const limit = 32
  let dialog: HTMLDialogElement
  let closeButton: HTMLButtonElement
  let picker = $state<QualifiedSourcePicker>()
  let labelInput = $state<HTMLInputElement>()
  let invoke: HTMLElement | undefined
  let profileId = $state('')
  let sources = $state<QualifiedSource[]>([])
  let targets = $state(new Map<string, QualifiedSource>())
  let items = $state<SourceLink[]>([])
  let offset = $state(0)
  let more = $state(false)
  let loading = $state(false)
  let saving = $state(false)
  let error = $state('')
  let notice = $state('')
  let draft = $state<{action: 'create' | 'update' | 'delete'; link?: SourceLink; target?: QualifiedSource; label: string; managed: boolean}>()
  let details = $state<QualifiedSource>()
  let detailsPath = $state<QualifiedSource[]>([])
  let live = true
  let sequence = 0
  let locked = $derived(busy || saving)
  let contextTitle = $derived(context === 'overlay' ? 'Managed shortcuts' : 'References')
  let managedAllowed = $derived(context === 'skills' || context === 'interests' || context === 'overlay')
  let current = $derived(items.find(item => item.id === draft?.link?.id))
  let stale = $derived(!!draft?.link && draft.link.revision !== current?.revision)
  let latestDetails = $derived(details && sources.find(item => item.id === details?.id))
  let domains = $derived(sources.filter(source => source.kind === 'domain'))
  let folders = $derived(managedFolders(sources))
  const retained=new NativeDraftEditor()
  function fields(){return {label:draft?.label ?? '',targetId:draft?.target?.id ?? ''}}
  $effect(()=>{
    const input=fields()
    if(draft && draft.action!=='delete' && retained.ready && !retained.candidate)untrack(()=>retained.capture(input))
  })

  onMount(() => {
    dialog.showModal()
    closeButton.focus()
    void load(0)
    window.addEventListener('portfolio-sources-changed', sourcesChanged)
    return () => {
      live = false
      retained.detach()
      sequence++
      window.removeEventListener('portfolio-sources-changed', sourcesChanged)
    }
  })

  function sourcesChanged() {
    if (!saving) void load(offset)
  }

  function explain(err: unknown) {
    const failure = sourceFailure(err)
    error = failure.message
    if (failure.expired) expired()
    return failure.reload
  }

  async function load(page: number) {
    const request = ++sequence
    const current = () => live && request === sequence
    loading = true
    error = ''
    try {
      const [result, registry, owner] = await Promise.all([
        listLinks(context, ownerId, page, limit), readSources(),
        profileId ? Promise.resolve(profileId) : readProfile().then(profile => profile.id),
      ])
      if (!current()) return
      if (page && !result.items.length) { await load(page - limit); return }
      const ids = [...new Set(result.items.filter(item => !item.missing).map(item => item.targetId))]
      const resolved = ids.length ? await resolveSources(ids) : []
      if (!current()) return
      targets = new Map(resolved.flatMap(item => item.source && item.status === 'available' ? [[item.id, item.source]] : []))
      items = result.items
      sources = registry
      profileId = owner
      offset = page
      more = result.more ?? items.length === limit
    } catch (err) {
      if (current()) explain(err)
    } finally {
      if (current()) loading = false
    }
  }

  async function begin(action: 'create' | 'update' | 'delete', button: HTMLElement, link: SourceLink | undefined = undefined) {
    invoke = button
    draft = {
      action, link, label: link?.label ?? '', target: action === 'update' && link ? targets.get(link.targetId) : undefined,
      managed: context === 'overlay' || !!link && link.targetKind !== 'entity',
    }
    if(action!=='delete')void retained.begin(context+'-link-'+action,link?.id ?? (ownerId || 'root'),link?.revision ?? 0,fields())
    error = ''
    notice = ''
    await tick()
    if (action !== 'delete') picker?.focusSearch()
  }

  async function finishEditor() {
    retained.detach()
    draft = undefined
    details = undefined
    detailsPath = []
    await tick()
    if (invoke?.isConnected) invoke.focus()
    else closeButton?.focus()
  }
  function cancel(){
    if(retained.clearWritten())void finishEditor()
  }

  function back() {
    if (locked) return
    if (detailsPath.length) {
      details = detailsPath.at(-1)
      detailsPath = detailsPath.slice(0, -1)
    } else if (draft || details) void cancel()
    else finish()
  }

  function keyboard(event: KeyboardEvent) {
    event.stopPropagation()
    if (sourceDialogKey(event, isTextEntry(event.target), event.target instanceof HTMLButtonElement, backBinding) === 'close') {
      event.preventDefault()
      back()
    }
  }

  function chosen(source: QualifiedSource) {
    if (!draft) return
    draft.target = source
    void tick().then(() => labelInput?.focus())
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    if (locked || !draft || stale || loading || retained.checking || retained.candidate) return
    const {action, link, target, label} = draft
    let mutation: LinkChange
    if (action === 'delete' && link) mutation = {action, id: link.id, revision: link.revision}
    else if (action === 'update' && link && target) mutation = {
      action, id: link.id, revision: link.revision, targetId: target.id, label,
    }
    else if (action === 'create' && target) mutation = {action, context, ownerId, targetId: target.id, label}
    else return
    saving = true
    error = ''
    const submitted=action==='delete'?undefined:retained.submitting(fields())
    try {
      await changeLink(mutation)
      if(submitted)retained.clearWritten(submitted)
      if (!live) return
      window.dispatchEvent(new Event('portfolio-sources-changed'))
      await load(offset)
      if (!live) return
      notice = action === 'delete' ? 'Reference removed.' : 'Reference saved.'
      await finishEditor()
    } catch (err) {
      if (live && explain(err)) {
        await load(offset)
        if (live && !error) error = 'The reference changed. Review the current entry before retrying.'
      }
    } finally { saving = false }
  }

  function showDetails(source: QualifiedSource, button: HTMLElement) {
    invoke = button
    details = source
    detailsPath = []
  }
</script>

<dialog bind:this={dialog} aria-labelledby={id + '-title'} onkeydown={keyboard} oncancel={event => { event.preventDefault(); back() }}>
  <h2 id={id + '-title'}>{contextTitle}</h2>
  <button bind:this={closeButton} disabled={locked} onclick={back}>{draft || details ? 'Back' : 'Close'}</button>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if details}
    {#key details.id}
      {#if latestDetails}
      <ManagedSourceDetails source={latestDetails} {sources} {expired} onSelect={source => {
        if (details) detailsPath = [...detailsPath, details]
        details = source
      }}/>
      {:else}<p role="status">This managed item is unavailable.</p>{/if}
    {/key}
  {:else}
    {#if loading}<p role="status">Loading references…</p>{/if}
    {#if draft}
      {#if draft.action !== 'delete'}
        {#if managedAllowed && context !== 'overlay'}
          <label>Source type
            <select value={draft.managed ? 'managed' : 'entity'} disabled={locked}
              onchange={event => { if (draft) { draft.managed = event.currentTarget.value === 'managed'; draft.target = undefined } }}>
              <option value="entity">Entity</option><option value="managed">Managed file or folder</option>
            </select>
          </label>
        {/if}
        {#if draft.target}
          <p>Selected · {draft.target.qualifiedId ?? draft.target.name}</p>
          <button disabled={locked} onclick={() => { if (draft) draft.target = undefined; void tick().then(() => picker?.focusSearch()) }}>Choose another source</button>
        {:else}
          {#key draft.managed}
            <QualifiedSourcePicker bind:this={picker} {profileId} {domains} {expired} search={searchSources}
              managedSearch={draft.managed ? searchSources : undefined}
              managedPath={source => folders.pathLabel(source.parentId ?? '')}
              label={draft.managed ? 'Find managed content' : 'Find an Entity'}
              disabled={locked} onSelect={chosen}/>
          {/key}
        {/if}
      {/if}
      <form onsubmit={submit}>
        {#if stale}
          {#if current}
            <p role="status">Current reference · {current.label || targets.get(current.targetId)?.name || 'Unnamed source'}</p>
            <button type="button" disabled={locked} onclick={() => { if (draft) draft.link = current }}>Use current revision</button>
          {:else}<p role="status">This reference is no longer available.</p>{/if}
        {/if}
        {#if draft.action === 'delete'}<p>Remove this reference?</p>
        {:else}<label>Display label <input bind:this={labelInput} bind:value={draft.label} readonly={locked} /></label>{/if}
        {#if draft.action!=='delete'}
          <NativeDraftControls draft={retained} revision={current?.revision ?? 0} busy={locked}
            targetAvailable={!stale} apply={input=>{
              if(!draft)return
              if(typeof input.label==='string')draft.label=input.label
              if(typeof input.targetId==='string'){
                const source=sources.find(item=>item.id===input.targetId)
                const managed=source?.kind==='file' || source?.kind==='folder'
                if(source && (managed && managedAllowed || source.kind==='entity' && context!=='overlay')){
                  draft.target=source
                  draft.managed=managed
                }else draft.target=undefined
              }
            }}/>
        {/if}
        <button disabled={locked || loading || stale || retained.checking || !!retained.candidate || (draft.action !== 'delete' && !draft.target)}>
          {draft.action === 'delete' ? 'Confirm removal' : 'Save reference'}
        </button>
        <button type="button" disabled={locked} onclick={cancel}>Cancel</button>
      </form>
    {:else}
      <button disabled={locked || loading || !profileId} onclick={event => begin('create', event.currentTarget)}>
        {context === 'overlay' ? 'Add shortcut' : 'Add reference'}
      </button>
      <button disabled={locked || loading} onclick={() => load(offset)}>Refresh references</button>
      {#if items.length}
        <ul>
          {#each items as link (link.id)}
            {@const target = targets.get(link.targetId)}
            <li>
              <strong>{link.label || target?.name || 'Unavailable source'}</strong>
              {#if link.missing || !target}<span>Source unavailable</span>
              {:else}
                <span>{target.qualifiedId ?? target.name}</span>
                {#if target.kind === 'file' || target.kind === 'folder'}
                  <button disabled={locked || loading} onclick={event => showDetails(target, event.currentTarget)}>Open managed item</button>
                {/if}
              {/if}
              <button disabled={locked || loading} onclick={event => begin('update', event.currentTarget, link)}>Edit reference</button>
              <button disabled={locked || loading} onclick={event => begin('delete', event.currentTarget, link)}>Remove…</button>
            </li>
          {/each}
        </ul>
      {:else if !loading && !error}<p>No references.</p>{/if}
      {#if offset || more}
        <button disabled={locked || loading || !offset} onclick={() => load(offset - limit)}>Previous references</button>
        <button disabled={locked || loading || !more} onclick={() => load(offset + limit)}>Next references</button>
      {/if}
    {/if}
  {/if}
</dialog>

<style>
  dialog { width: min(36rem, calc(100% - 2rem)); max-height: calc(100% - 2rem); padding: 1rem; overflow: auto; border: 1px solid var(--line); border-radius: .45rem; background: var(--paper); color: inherit; }
  dialog::backdrop { background: #24363135; }
  form, li { margin-block: .5rem; overflow-wrap: anywhere; }
  li span, input { display: block; }
  ul { list-style: none; padding: 0; }
</style>
