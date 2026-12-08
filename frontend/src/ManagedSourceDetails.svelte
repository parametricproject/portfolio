<script lang="ts">
  import {onMount, tick} from 'svelte'
  import {mediaV1, inspectLinks, type SourceLink, type WorkTarget} from './api'
  import type {QualifiedSource} from './qualified-source-contract'
  import {managedWorkTarget} from './managed-location'
  import {sourceFailure} from './source-errors'
  import {sourceDownloadName} from './source-import'

  let {source, sources, expired, inspect = false, onSelect, onOpenLocation, openingLocation = false}: {
    source: QualifiedSource
    sources: readonly QualifiedSource[]
    expired: () => void
    inspect?: boolean
    onSelect: (source: QualifiedSource) => void
    onOpenLocation?: (sourceId: string, target: WorkTarget, control: HTMLButtonElement) => Promise<void>
    openingLocation?: boolean
  } = $props()

  let preview = $state(false)
  let canvas = $state<HTMLCanvasElement>()
  let mediaPending = $state(false)
  let mediaError = $state('')
  let rows = $state<SourceLink[]>([])
  let offset = $state(0)
  let more = $state(false)
  let reading = $state(false)
  let referenceError = $state('')
  let live = true
  let generation = 0
  let transfer: AbortController | undefined
  const limit = 32
  let children = $derived(sources.filter(item => item.parentId === source.id &&
    (item.kind === 'file' || item.kind === 'folder')))

  onMount(() => {
    function refresh() {
      if (inspect) void read(offset)
      clearMedia()
    }
    if (inspect) void read(0)
    window.addEventListener('portfolio-sources-changed', refresh)
    return () => {
      live = false
      generation++
      window.removeEventListener('portfolio-sources-changed', refresh)
      clearMedia()
    }
  })

  function clearMedia() {
    transfer?.abort()
    preview = false
  }

  async function read(page: number) {
    const sequence = ++generation
    reading = true
    referenceError = ''
    try {
      const result = await inspectLinks(source.id, page, limit)
      if (!live || sequence !== generation) return
      rows = result.items
      offset = page
      more = result.more ?? rows.length === limit
    } catch (err) {
      if (!live || sequence !== generation) return
      const failure = sourceFailure(err)
      referenceError = failure.message
      if (failure.expired) expired()
    } finally {
      if (live && sequence === generation) reading = false
    }
  }

  async function media(kind: 'preview' | 'download') {
    clearMedia()
    const controller = new AbortController()
    transfer = controller
    mediaPending = true
    mediaError = ''
    try {
      if (kind === 'preview') {
        const result = await mediaV1.preview(source.id, controller.signal)
        const bitmap = await createImageBitmap(result.blob)
        try {
          if (!live || controller.signal.aborted) return
          preview = true
          await tick()
          if (!live || controller.signal.aborted || !canvas) return
          const scale = Math.min(1, 640 / bitmap.width, 360 / bitmap.height)
          canvas.width = Math.max(1, Math.round(bitmap.width * scale))
          canvas.height = Math.max(1, Math.round(bitmap.height * scale))
          canvas.getContext('2d')?.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
        } finally { bitmap.close() }
      } else {
        const blob = await mediaV1.download(source.id, controller.signal)
        if (!live || controller.signal.aborted) return
        const url = URL.createObjectURL(blob)
        const anchor = document.createElement('a')
        anchor.href = url
        anchor.download = sourceDownloadName(source.name)
        document.body.append(anchor)
        try { anchor.click() }
        finally {
          anchor.remove()
          setTimeout(() => URL.revokeObjectURL(url), 1000)
        }
      }
    } catch (err) {
      if (!live || controller.signal.aborted) return
      const failure = sourceFailure(err)
      mediaError = kind === 'preview' && !failure.expired
        ? 'A validated raster preview is unavailable. Use Download to export the original.' : failure.message
      if (failure.expired) expired()
    } finally {
      if (live) mediaPending = false
    }
  }
</script>

<h3>{source.name}</h3>
{#if source.kind === 'file'}
  <p>{(source.size ?? 0).toLocaleString()} bytes</p>
  <button disabled={mediaPending} onclick={() => media('preview')}>Preview image</button>
  <button disabled={mediaPending} onclick={() => media('download')}>Download</button>
  {#if mediaPending}<button onclick={clearMedia}>Stop transfer</button>{/if}
  {#if mediaError}<p role="alert">{mediaError}</p>{/if}
  {#if preview}<figure aria-label={'Preview of ' + source.name}><canvas bind:this={canvas}>Preview of {source.name}</canvas></figure>{/if}
{:else if source.kind === 'folder'}
  {#if children.length}
    <ul aria-label="Folder contents">
      {#each children as child (child.id)}
        <li><button onclick={() => onSelect(child)}>{child.name} · {child.kind === 'file' ? 'File' : 'Folder'}</button></li>
      {/each}
    </ul>
  {:else}<p>This folder is empty.</p>{/if}
{/if}
{#if inspect}
  <h4>References</h4>
  <button disabled={reading} onclick={() => read(offset)}>Refresh references</button>
  {#if referenceError}<p role="alert">{referenceError}</p>{/if}
  {#if reading}<p role="status">Loading references…</p>{/if}
  {#if rows.length}
    <ul aria-label="References">
      {#each rows as row (row.id)}
        {@const location = source.kind === 'file' ? managedWorkTarget(source.id, row) : undefined}
        <li>
          {row.label || row.context}
          {#if row.context === 'project'}
            <span>Project {row.projectId} · Workspace {row.workspaceId} · Focus {row.focusId} · Element {row.ownerId}</span>
            {#if location && onOpenLocation}
              <button disabled={reading || !!referenceError || mediaPending || openingLocation}
                onclick={event => onOpenLocation?.(source.id, location, event.currentTarget)}>Open location</button>
            {/if}
          {:else}
            <span>{row.context}{row.ownerId ? ' · ' + row.ownerId : ''}</span>
          {/if}
        </li>
      {/each}
    </ul>
  {:else if !reading && !referenceError}<p>No references.</p>{/if}
  {#if offset || more}
    <button disabled={reading || !offset} onclick={() => read(offset - limit)}>Previous references</button>
    <button disabled={reading || !more} onclick={() => read(offset + limit)}>Next references</button>
  {/if}
{/if}

<style>
  figure { margin: .5rem 0; }
  canvas { display: block; max-width: 100%; height: auto; }
  span { display: block; overflow-wrap: anywhere; }
</style>
