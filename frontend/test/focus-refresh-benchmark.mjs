// Run from frontend with node test/focus-refresh-benchmark.mjs.
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {build} from 'vite'
import {scrollWindow} from '../src/viewport.ts'

const fixture = JSON.parse(readFileSync(new URL('../../docs/contracts/fixtures/focus-v1.json', import.meta.url)))
const bundle = await build({logLevel:'error', ssr:{noExternal:true}, build:{ssr:'test/project-render.ts', write:false}})
const entry = bundle.output.find(chunk => chunk.isEntry)
const {readFocusSnapshot, card} = await import('data:text/javascript;base64,' + Buffer.from(entry.code).toString('base64'))

for (const origin of [0, 2 ** 30]) {
  const track = scrollWindow(origin, 1, 1024)
  assert.equal(track.start > 0, origin > 0)
  const details = new Map()
  const entries = Array.from({length:64}, (_, i) => {
    const base = fixture.detail
    const focus = {...base.focus, id:'focus-' + i, rect:{...base.focus.rect, x:(i < 32 ? 0 : 2 ** 30) + (i % 32) * 128}, elementCount:32}
    const elements = Array.from({length:32}, (_, j) => ({
      ...base.elements[0], id:focus.id + '-text-' + j, focusId:focus.id, order:j, body:'Example text '.repeat(20),
    }))
    details.set(focus.id, JSON.stringify({...base, focus, elements}))
    return focus
  })
  const list = JSON.stringify({entries, workspaceId:fixture.scope.workspaceId, compositionRevision:1})
  const reads = [], renders = []
  for (let trial = 0; trial < 23; trial++) {
    let calls = 0
    const start = performance.now()
    const snapshot = await readFocusSnapshot({
      composition:async () => JSON.parse(list),
      detail:async (_, id) => { calls++; return JSON.parse(details.get(id)) },
    }, fixture.scope, () => true)
    const loaded = performance.now()
    assert.equal(calls, entries.length)
    let visibleCards = 0
    for (const detail of snapshot.rows) {
      const {x, width} = detail.focus.rect
      const left = x - track.start
      if (left < track.offset + 1024 && left + width > track.offset) {
        card(detail, false, [], left)
        visibleCards++
      }
    }
    assert.equal(visibleCards, 8)
    const rendered = performance.now()
    if (trial >= 3) { reads.push(loaded - start); renders.push(rendered - loaded) }
  }
  function summary(times) {
    times.sort((a,b) => a-b)
    return {medianMs:+((times[9]+times[10])/2).toFixed(2), p95Ms:+times[18].toFixed(2)}
  }
  console.log(JSON.stringify({origin, detailReads:entries.length, elements:64*32, visibleCards:8,
    inMemorySnapshot:summary(reads), cardSSR:summary(renders)}))
}
