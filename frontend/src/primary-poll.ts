// SPDX-License-Identifier: Apache-2.0
export interface PrimaryChange {
  cursor: number
  changed: boolean
  gap: boolean
  replacementPreview: boolean
}

export function pollPrimaryChanges({
  read, resnapshot, observed, failed, ready,
  interval = 2500,
}: {
  read: (cursor: number) => Promise<PrimaryChange>
  resnapshot: (active: () => boolean) => Promise<boolean>
  observed: (change: PrimaryChange) => void
  failed: (error: unknown) => void
  ready: () => boolean
  interval?: number
}) {
  let running = true
  let needsSnapshot = false
  let cursor = 0
  let timer: ReturnType<typeof setTimeout>
  const active = () => running

  async function poll() {
    try {
      if (!running || !ready()) return
      const result = await read(cursor)
      if (!running || !ready()) return
      if (needsSnapshot || result.changed || result.gap) {
        if (!await resnapshot(active) || !running) return
        needsSnapshot = false
      }
      cursor = result.cursor
      observed(result)
    } catch (error) {
      if (running) {
        needsSnapshot = true
        cursor = 0
        failed(error)
      }
    } finally {
      if (running) timer = setTimeout(poll, interval)
    }
  }
  void poll()
  return () => {
    running = false
    clearTimeout(timer)
  }
}
