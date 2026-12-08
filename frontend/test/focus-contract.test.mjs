import test from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {focusV1, RequestError} from '../src/api.ts'

const f = JSON.parse(readFileSync(new URL('../../docs/contracts/fixtures/focus-v1.json', import.meta.url)))

test('v1 adapter carries scope and preconditions across the Genesis, edit and deletion sequence', async t => {
  const calls = [
    ['composition', {}, f.empty],
    ['create', f.genesis, f.receipt],
    ['receipt', {requestId:f.genesis.requestId}, f.receipt],
    ['detail', {focusId:f.receipt.focusId}, f.detail],
    ['text', f.textChange, f.afterText],
    ['text', f.textChange, {error:f.staleText.error}, f.staleText.status],
    ['change', f.confirmedDelete, {...f.empty, compositionRevision:3}]
  ]
  const prior = Object.getOwnPropertyDescriptor(globalThis, 'sessionStorage')
  Object.defineProperty(globalThis, 'sessionStorage', {configurable:true, value:{getItem:()=>'synthetic'}})
  t.after(()=>{if(prior) Object.defineProperty(globalThis,'sessionStorage',prior); else delete globalThis.sessionStorage})
  t.mock.method(globalThis, 'fetch', async (url, init) => {
    const [suffix, command, response, status=200] = calls.shift()
    assert.equal(url, '/api/v1/focus/' + suffix)
    assert.equal(init.method, 'POST')
    assert.equal(init.headers.get('Authorization'), 'Bearer synthetic')
    assert.deepEqual(JSON.parse(init.body), {...f.scope, ...command})
    return Response.json(response, {status})
  })
  assert.deepEqual(await focusV1.composition(f.scope), f.empty)
  const receipt = await focusV1.genesis(f.scope, f.genesis)
  assert.deepEqual(await focusV1.receipt(f.scope, receipt.requestId), receipt)
  const initial = await focusV1.detail(f.scope, receipt.focusId)
  assert.equal(initial.elements[0].id, receipt.elementId)
  assert.equal(initial.elements[0].body, '')
  const edited = await focusV1.text(f.scope, f.textChange)
  assert.equal(edited.elements[0].contentRevision, 2)
  assert.equal(edited.focus.revision, f.confirmedDelete.revision)
  await assert.rejects(focusV1.text(f.scope, f.textChange), e => e instanceof RequestError && e.status === 409)
  assert.deepEqual((await focusV1.change(f.scope, f.confirmedDelete)).entries, [])
  assert.equal(calls.length, 0)
})

test('one departure guard owns the transition, and failed saves and replaced owners block it',async()=>{
  const {ProjectDepartureGate}=await import('../src/shell.ts')
  const gate=new ProjectDepartureGate()
  let resolve, commits=0
  const proceed=async()=>{commits++}
  const waiting=gate.run(()=>new Promise(done=>{resolve=done}),()=>true,proceed)
  await gate.run(async()=>assert.fail('duplicate prompt'),()=>true,proceed)
  resolve(false)
  await waiting
  await assert.rejects(gate.run(async()=>{throw Error('save failed')},()=>true,proceed))
  await gate.run(async()=>true,()=>false,proceed)
  assert.equal(commits,0)
  await gate.run(async()=>true,()=>true,proceed)
  assert.equal(commits,1)
})

test('Overlay Menu confirmation precedes draft resolution and native departure',async()=>{
  const {ProjectDepartureGate}=await import('../src/shell.ts')
  const {overlayMenuAction}=await import('../src/overlay-menu.ts')
  const gate=new ProjectDepartureGate()
  const menu=overlayMenuAction(()=>{})
  const calls=[]
  async function activate(confirmed,allowDraftDeparture){
    await menu({
      projectId:'project',
      confirm:()=>{calls.push('confirm');return confirmed},
      resume:()=>calls.push('restore'),
      onMenu:()=>gate.run(async()=>{calls.push('draft');return allowDraftDeparture},
        ()=>true,async()=>{calls.push('return')})
    })
    return calls.splice(0)
  }
  assert.deepEqual(await activate(false,true),['confirm','restore'])
  assert.deepEqual(await activate(true,false),['confirm','draft'])
  assert.deepEqual(await activate(true,true),['confirm','draft','return'])
})
