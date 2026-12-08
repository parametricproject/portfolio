<script lang="ts">
  import {onMount, tick} from 'svelte'
  import {RequestError} from './api'
  import {isTextEntry, sourceDialogKey} from './navigation'
  import {changeTimer, readTimer, type TimerSnapshot} from './api'

  let {busy, expired, backBinding, finish}: {
    busy: boolean
    expired: () => void
    backBinding: string
    finish: () => void
  } = $props()

  let dialog: HTMLDialogElement
  let closeButton: HTMLButtonElement
  let heading: HTMLHeadingElement
  let snapshot = $state<TimerSnapshot>()
  let now = $state(Date.now())
  let seconds = $state<number>()
  let pending = $state(false)
  let error = $state('')
  let live = true
  let sequence = 0
  let displayed = $derived(snapshot?.state === 'running'
    ? Math.max(0, Math.ceil(snapshot.deadline - now / 1000))
    : snapshot?.remainingSeconds ?? 0)
  let time = $derived([Math.floor(displayed / 3600), Math.floor(displayed / 60) % 60, displayed % 60]
    .map(unit => String(unit).padStart(2, '0')).join(':'))

  onMount(() => {
    dialog.showModal()
    closeButton.focus()
    void refresh()
    const clock = setInterval(() => {
      now = Date.now()
      if (snapshot?.state === 'running' && displayed === 0 && !pending) void refresh()
    }, 1000)
    const poll = setInterval(() => { if (!pending) void refresh() }, 5000)
    return () => {
      live = false
      sequence++
      clearInterval(clock)
      clearInterval(poll)
    }
  })

  async function refresh() {
    const request = ++sequence
    try {
      const next = await readTimer()
      if (live && sequence === request) snapshot = next
    } catch (err) {
      if (live && sequence === request) report(err)
    }
  }

  function report(err: unknown) {
    if (err instanceof RequestError && err.status === 401) expired()
    else error = err instanceof RequestError && err.status === 409
      ? 'The countdown changed. Review its current state and try again.' : 'Could not update the countdown. Retry to refresh it.'
  }

  async function update(action: 'start' | 'pause' | 'resume' | 'reset') {
    if (!snapshot || busy || pending) return
    if (action === 'start' && (seconds === undefined || !Number.isInteger(seconds) || seconds < 1 || seconds > 604800)) return
    const request = ++sequence
    const revision = snapshot.revision
    pending = true
    error = ''
    try {
      const next = await changeTimer(action === 'start' ? {action, revision, seconds: seconds!} : {action, revision})
      if (live && sequence === request) {
        snapshot = next
        now = Date.now()
        window.dispatchEvent(new Event('portfolio-timer-changed'))
        await tick()
        if (live && !dialog.contains(document.activeElement)) heading.focus()
      }
    } catch (err) {
      if (live && sequence === request) {
        report(err)
        if (err instanceof RequestError && err.status === 409) await refresh()
      }
    } finally {
      pending = false
    }
  }

  function back() {
    if (!pending) finish()
  }

  function keyboard(event: KeyboardEvent) {
    event.stopPropagation()
    if (sourceDialogKey(event, isTextEntry(event.target), event.target instanceof HTMLButtonElement, backBinding) === 'close') {
      event.preventDefault()
      back()
    }
  }
</script>

<dialog bind:this={dialog} aria-labelledby="timer-heading" onkeydown={keyboard} oncancel={event => { event.preventDefault(); back() }}>
  <h2 id="timer-heading" tabindex="-1" bind:this={heading}>Countdown</h2>
  <button bind:this={closeButton} disabled={pending} onclick={back}>Close</button>
  {#if error}<p role="alert">{error}</p><button disabled={pending} onclick={() => { error = ''; void refresh() }}>Refresh countdown</button>{/if}
  {#if snapshot}
    <p role="status">{snapshot.state === 'idle' ? 'Ready' : snapshot.state === 'running' ? 'Running' : snapshot.state === 'paused' ? 'Paused' : 'Completed'}</p>
    <p role="timer" aria-label="Time remaining">{time}</p>
    {#if snapshot.state === 'idle' || snapshot.state === 'completed'}
      <form onsubmit={event => { event.preventDefault(); void update('start') }}>
        <label>Duration in seconds <input type="number" min="1" max="604800" step="1" required bind:value={seconds}/></label>
        <button disabled={busy || pending}>Start countdown</button>
      </form>
    {:else if snapshot.state === 'running'}
      <button disabled={busy || pending} onclick={() => update('pause')}>Pause</button>
    {:else}
      <button disabled={busy || pending} onclick={() => update('resume')}>Resume</button>
    {/if}
    {#if snapshot.state !== 'idle'}<button disabled={busy || pending} onclick={() => update('reset')}>Reset</button>{/if}
  {:else if !error}<p role="status">Loading countdown…</p>{/if}
</dialog>

<style>
  dialog { width: min(24rem, calc(100% - 2rem)); max-height: calc(100% - 2rem); padding: 1rem; overflow: auto; border: 1px solid var(--line); border-radius: .45rem; background: var(--paper); color: inherit; }
  dialog::backdrop { background: #24363135; }
  input { display: block; width: 100%; }
  [role=timer] { font-size: 1.5rem; font-variant-numeric: tabular-nums; }
</style>
