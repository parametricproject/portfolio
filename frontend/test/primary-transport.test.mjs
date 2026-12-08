// SPDX-License-Identifier: Apache-2.0
import assert from 'node:assert/strict'
import test from 'node:test'
import {AsyncLocalStorage} from 'node:async_hooks'
import {createHash} from 'node:crypto'
import {primaryJSON,primaryTransfer,selectPrimaryContext,switchPrimaryProfile,ownerLogin,primaryLogout,
  hasPrimarySession,hasPrimaryOwnerSession,resumeInactiveContext,inactiveContexts,forgetInactiveContext,ownerSessions,
  previousWork,parkPrimaryContext,writePreviousLocation,browserWorkLocks,coarseDeviceLabel,formatBrowserDevice,renameOwnerDevice,
  ownerConnectivity,stageOwnerCertificate} from '../src/primary-client.ts'
import {certificateReplacementFailure,normalizeCertificateFingerprint,submittedCertificateFingerprint} from '../src/certificate-replacement.ts'
import {RequestError} from '../src/request-error.ts'
import {createPersistentDraftStorage,discardPreviousWorkDrafts,previousWorkHasLocalDrafts} from '../src/persistent-drafts.ts'
import {inspectBackup,rollbackInfo,readRecoveryStatus,streamBackup,requestBackupDownload,submitBackupDownload} from '../src/recovery-api.ts'

function storage(){
  const values=new Map()
  return {
    get length(){return values.size},
    key:index=>[...values.keys()][index] ?? null,
    getItem:key=>values.get(key) ?? null,
    setItem:(key,value)=>values.set(key,value),
    removeItem:key=>values.delete(key),
  }
}
function gate(){
  let open
  const promise=new Promise(resolve=>open=resolve)
  return {open,promise}
}

test('certificate replacement compares the leaf DER fingerprint and distinguishes ambiguous outcomes',async t=>{
  browser(t)
  const der=Buffer.from([0,1,0,255])
  const expected=createHash('sha256').update(der).digest('hex')
  const pem=bytes=>`-----BEGIN CERTIFICATE-----\r\n${bytes.toString('base64')}\r\n-----END CERTIFICATE-----\r\n`
  const chain=pem(der)+pem(Buffer.from('other chain certificate'))
  assert.equal(await submittedCertificateFingerprint(chain),expected)
  assert.equal(await submittedCertificateFingerprint('malformed PEM'),undefined)
  const key='synthetic fixture key',password='synthetic fixture password'
  let outcome='durability'
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    assert.equal(init.headers.get('X-Portfolio-CSRF'),owner.csrf)
    if(path==='/api/owner/connectivity'){
      assert.equal(init.method,'GET')
      return Response.json({https:true,origin:'https://fixture.invalid',replace:true,certificateFingerprint:expected.toUpperCase()})
    }
    assert.equal(path,'/api/owner/certificate')
    assert.equal(init.method,'POST')
    assert.deepEqual(JSON.parse(init.body),{password,chain,key})
    if(outcome==='durability')return Response.json({error:'certificate_durability_uncertain'},{status:503})
    if(outcome==='not-published')return Response.json({error:'certificate_not_published'},{status:503})
    if(outcome==='rejected')return Response.json({error:'invalid_input'},{status:400})
    if(outcome==='lost')throw new TypeError('Response unavailable')
    return new Response(null,{status:204})
  })
  const replace=()=>stageOwnerCertificate(password,chain,key)
  await assert.rejects(replace(),error=>certificateReplacementFailure(error)==='durability-uncertain')
  assert.equal(normalizeCertificateFingerprint((await ownerConnectivity()).certificateFingerprint),expected)
  assert.equal(normalizeCertificateFingerprint('unverified'),undefined)
  outcome='rejected'
  await assert.rejects(replace(),error=>certificateReplacementFailure(error)==='rejected')
  outcome='not-published'
  await assert.rejects(replace(),error=>certificateReplacementFailure(error)==='rejected')
  outcome='lost'
  await assert.rejects(replace(),error=>certificateReplacementFailure(error)==='response-unconfirmed')
  assert.equal(certificateReplacementFailure(new RequestError(409,'context_changed')),'response-unconfirmed')
  assert.equal(certificateReplacementFailure(new RequestError(408,'request_timeout')),'response-unconfirmed')
  assert.equal(certificateReplacementFailure(new RequestError(503,'operation_unavailable')),'response-unconfirmed')
  assert.equal(certificateReplacementFailure(new RequestError(500,'certificate_not_published')),'response-unconfirmed')
  outcome='saved'
  await replace()
})
const changed=error=>error.status===409 && error.message==='context_changed'
const AUTH='portfolio.primary.auth',SCOPE='portfolio.primary.context'
const owner={sessionId:'owner',csrf:'synthetic'},base={contextId:'context',profileId:'profile',generation:'one'}
let sequence=0
function browser(t){
  const tabs=new AsyncLocalStorage(),tab=storage(),shared=storage(),queues=new Map()
  tab.setItem(AUTH,JSON.stringify(owner));tab.setItem(SCOPE,JSON.stringify({...base,contextId:'context-'+(++sequence)}))
  for(const [name,descriptor] of Object.entries({
    sessionStorage:{get:()=>tabs.getStore() ?? tab},localStorage:{value:shared},window:{value:{location:{protocol:'https:'},localStorage:shared}},
    navigator:{value:{locks:{query:async()=>({held:[...queues.keys()].map(name=>({name}))}),request:async(name,options,run)=>{
      if(typeof options==='function'){run=options;options={}}
      const prior=queues.get(name)
      if(prior && options.ifAvailable)return run(null)
      const next=gate()
      queues.set(name,next.promise)
      if(prior)await prior
      try{return await run({name})}
      finally{if(queues.get(name)===next.promise)queues.delete(name);next.open()}
    }}}}
  })){
    const old=Object.getOwnPropertyDescriptor(globalThis,name)
    Object.defineProperty(globalThis,name,{...descriptor,configurable:true})
    t.after(()=>{if(old)Object.defineProperty(globalThis,name,old);else delete globalThis[name]})
  }
  return {tab,tabs,shared}
}
function deferredBody(t){
  const start=gate(),finish=gate()
  const calls=[]
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    calls.push([path,init])
    return {ok:true,status:200,json:async()=>{start.open();return finish.promise}}
  })
  return {start:start.promise,finish:finish.open,calls}
}

test('native content and transfer readers drop delayed bodies across every scope dimension',async t=>{
  const {tab}=browser(t)
  for(const transfer of [false,true])for(const field of ['sessionId','profileId','contextId','generation']){
    const body=deferredBody(t)
    const value=transfer?primaryTransfer('/api/media/detail','GET',undefined,undefined,r=>r.json()):primaryJSON('/api/projects','GET')
    await body.start
    const key=field==='sessionId'?AUTH:SCOPE,previous=tab.getItem(key)
    tab.setItem(key,JSON.stringify({...JSON.parse(previous),[field]:'changed'}))
    body.finish({private:'old'})
    await assert.rejects(value,changed)
    tab.setItem(key,previous)
    globalThis.fetch.mock.restore()
  }
})

test('recovery JSON and download tickets are fenced through body parsing and the form handoff',async t=>{
  const {tab}=browser(t)
  for(const read of [()=>inspectBackup(new Blob()),rollbackInfo,readRecoveryStatus,requestBackupDownload]){
    const body=deferredBody(t)
    const value=read()
    await body.start
    const previous=tab.getItem(AUTH)
    tab.setItem(AUTH,JSON.stringify({...owner,sessionId:'resumed'}))
    body.finish({ticket:'old'})
    await assert.rejects(value,changed)
    tab.setItem(AUTH,previous)
    globalThis.fetch.mock.restore()
  }
  t.mock.method(globalThis,'fetch',async()=>Response.json({ticket:'handoff'}))
  const ticket=await requestBackupDownload()
  tab.setItem(SCOPE,JSON.stringify({...base,profileId:'switched'}))
  assert.throws(()=>submitBackupDownload({},'https://example.invalid',ticket),changed)
})

test('export reader cancels a delayed chunk after the selected generation changes',async t=>{
  const {tab}=browser(t),started=gate()
  let enqueue,cancelled=false
  t.mock.method(globalThis,'fetch',async()=>new Response(new ReadableStream({
    pull(controller){enqueue=()=>controller.enqueue(new Uint8Array([1]));started.open()},
    cancel(){cancelled=true}
  },{highWaterMark:0})))
  const reader=(await streamBackup()).getReader(),chunk=reader.read()
  await started.promise
  tab.setItem(SCOPE,JSON.stringify({...base,generation:'two'}))
  enqueue()
  await assert.rejects(chunk,changed)
  assert.equal(cancelled,true)
})

test('concurrent and delayed login forms join one cookie session; explicit resume owns its Web Lock',async t=>{
  const {tabs,tab}=browser(t),peer=storage()
  tab.removeItem(AUTH)
  let cookie=null,logins=0,bootstraps=0,resumes=0
  const started=gate(),complete=gate(),profiles=[{id:'profile'}]
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    if(path==='/api/owner/browser-session'){
      bootstraps++
      assert.equal(init.headers.get('X-Portfolio-Tab'),'open')
      return cookie?Response.json(cookie):Response.json({error:'session_required'},{status:401})
    }
    if(path==='/api/owner/login'){
      logins++;started.open();await complete.promise;cookie=owner
      return Response.json(owner)
    }
    assert.equal(init.headers.get('X-Portfolio-CSRF'),owner.csrf)
    if(path==='/api/owner/profiles')return Response.json(profiles)
    if(path==='/api/client-context/resume'){resumes++;return Response.json({...base,contextId:JSON.parse(init.body).contextId})}
    if(path==='/api/client-context')return Response.json({...base,contextId:'different'})
    throw Error(path)
  })
  const other=await import('../src/primary-client.ts?peer-login')
  const first=tabs.run(tab,()=>ownerLogin('synthetic'))
  await started.promise
  const second=tabs.run(peer,()=>other.ownerLogin('delayed'))
  complete.open()
  assert.deepEqual(await Promise.all([first,second]),[profiles,profiles])
  await tabs.run(peer,()=>other.ownerLogin('late'))
  assert.deepEqual([logins,bootstraps],[1,3])
  assert.equal(hasPrimarySession(),false)
  await resumeInactiveContext('original')
  assert.equal(hasPrimarySession(),true)
  await assert.rejects(tabs.run(peer,()=>other.resumeInactiveContext('original')),/Another tab/)
  assert.equal(resumes,1)
  // A duplicated tab inherits tab storage but cannot submit input on the new context.
  for(const key of [AUTH,SCOPE,'portfolio.primary.context-session'])peer.setItem(key,tab.getItem(key))
  await assert.rejects(tabs.run(peer,()=>other.primaryJSON('/api/projects','POST',{name:'unsubmitted'})),changed)
  assert.equal(JSON.parse(peer.getItem(SCOPE)).contextId,'different')
  assert.equal(JSON.parse(tab.getItem(SCOPE)).contextId,'original')
})

test('inactive-context selection and retirement use explicit authenticated commands',async t=>{
  const {tab}=browser(t),rows=[{contextId:'recoverable',profileId:base.profileId}]
  const seen=[]
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    seen.push([path,init.method,JSON.parse(init.body ?? 'null')])
    assert.equal(init.headers.get('X-Portfolio-CSRF'),owner.csrf)
    if(path.endsWith('/resume'))return Response.json({...base,contextId:'recoverable'})
    return init.method==='DELETE'?new Response(null,{status:204}):Response.json(rows)
  })
  assert.deepEqual(await inactiveContexts(),rows)
  const next=await resumeInactiveContext('recoverable')
  assert.deepEqual(JSON.parse(tab.getItem(SCOPE)),next)
  await forgetInactiveContext('other','fresh')
  assert.deepEqual(JSON.parse(tab.getItem(SCOPE)),next)
  assert.deepEqual(seen,[
    ['/api/owner/inactive-contexts','GET',null],['/api/client-context/resume','POST',{contextId:'recoverable',confirm:true}],
    ['/api/owner/inactive-contexts','DELETE',{contextId:'other',password:'fresh'}]
  ])
})

test('logout and explicit same-context resume never replay an outstanding native write',async t=>{
  const {tab}=browser(t)
  const original=JSON.parse(tab.getItem(SCOPE)),started=gate(),finish=gate(),keys=[]
  let signedIn=true
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    switch(path){
      case '/api/projects':
        keys.push(init.headers.get('Idempotency-Key'))
        if(keys.length===1)return {ok:true,status:200,json:async()=>{started.open();await finish.promise;return {old:true}}}
        return Response.json({accepted:true})
      case '/api/owner/session': signedIn=false;return new Response(null,{status:204})
      case '/api/owner/browser-session': return Response.json({error:'session_required'},{status:401})
      case '/api/owner/login': signedIn=true;return Response.json({sessionId:'new-session',csrf:'new-csrf'})
      case '/api/owner/profiles': return Response.json([{id:base.profileId}])
      case '/api/client-context/resume': return Response.json(original)
      default: throw Error(path)
    }
  })
  const body={name:'unfinished'}
  const oldWrite=primaryJSON('/api/projects','POST',body)
  await started.promise
  await primaryLogout()
  assert.equal(signedIn,false)
  await ownerLogin('fresh')
  assert.equal(hasPrimaryOwnerSession(),true)
  assert.equal(hasPrimarySession(),false)
  await assert.rejects(primaryJSON('/api/projects','POST',body),e=>e.status===401)
  finish.open()
  await assert.rejects(oldWrite,changed)
  assert.equal(hasPrimaryOwnerSession(),true)
  await selectPrimaryContext(original.profileId,true)
  assert.equal(keys.length,1)
  assert.deepEqual(await primaryJSON('/api/projects','POST',body),{accepted:true})
  assert.notEqual(keys[0],keys[1])
})

test('a delayed unauthenticated response is fenced when another tab changes the browser session',async t=>{
  const {tab,shared}=browser(t),started=gate(),finish=gate()
  tab.removeItem(AUTH)
  t.mock.method(globalThis,'fetch',async()=>({ok:false,status:401,json:async()=>{
    started.open();await finish.promise;return {error:'session_required'}
  }}))
  const old=ownerSessions()
  await started.promise
  shared.setItem('portfolio.primary.browser-session-id','new-browser-session')
  finish.open()
  await assert.rejects(old,changed)
})

test('parking scoped work preserves browser authentication and does not retire the workspace',async t=>{
  const {tab}=browser(t),original=JSON.parse(tab.getItem(SCOPE)),sent=[]
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    sent.push([path,init.method])
    assert.equal(init.headers.get('X-Portfolio-CSRF'),owner.csrf)
    if(path==='/api/owner/work')return Response.json([{...original,projectName:'Fixture Project',available:true}])
    if(path==='/api/client-context/resume')return Response.json(original)
    assert.equal(init.headers.get('X-Portfolio-Context'),original.contextId)
    if(init.method==='PUT')assert.deepEqual(JSON.parse(init.body),{projectName:'Fixture Project'})
    return new Response(null,{status:204})
  })
  await resumeInactiveContext(original.contextId,original.profileId)
  assert.deepEqual(await browserWorkLocks(),{own:original.contextId,busy:new Set()})
  await assert.rejects(forgetInactiveContext(original.contextId,'fresh'),/Another tab/)
  await writePreviousLocation({projectName:'Fixture Project'})
  await parkPrimaryContext()
  assert.equal(hasPrimaryOwnerSession(),true)
  assert.equal(hasPrimarySession(),false)
  assert.equal(JSON.parse(tab.getItem(SCOPE)).contextId,original.contextId)
  assert.equal((await previousWork())[0].projectName,'Fixture Project')
  assert.deepEqual(sent,[
    ['/api/client-context/resume','POST'],['/api/client-context/work','PUT'],['/api/client-context/park','POST'],['/api/owner/work','GET'],
  ])
})

test('browser labels use only coarse operating-system and browser categories',()=>{
  assert.equal(coarseDeviceLabel('Mozilla/5.0 (X11; Linux x86_64) HeadlessChrome/158.0.0.0 Safari/537.36'),'Chrome on Linux')
  assert.equal(coarseDeviceLabel('Mozilla/5.0 (iPhone; CPU iPhone OS 26) AppleWebKit Version/26 Safari/604.1'),'Safari on iPhone')
  assert.equal(coarseDeviceLabel('Mozilla/5.0 (iPad; CPU OS 26) AppleWebKit Version/26 Safari/604.1'),'Safari on iPad')
  assert.equal(coarseDeviceLabel('Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit Version/26 Safari/604.1'),'Safari on Mac/iPad')
  assert.equal(coarseDeviceLabel('Mozilla/5.0 (X11; Fedora; Linux x86_64; rv:161.0) Firefox/161.0'),'Firefox on Fedora Linux')
  assert.equal(coarseDeviceLabel('Mozilla/5.0 (X11; CrOS x86_64) Chrome/158.0'),'Chrome on ChromeOS')
  assert.equal(coarseDeviceLabel('private user agent'),'Browser')
  assert.equal(formatBrowserDevice('Laptop','Chrome on Linux'),'Laptop · Chrome on Linux')
  assert.equal(formatBrowserDevice('Chrome on Linux','Chrome on Linux'),'Chrome on Linux')
  assert.equal(formatBrowserDevice(undefined,'Safari on Mac/iPad'),'Safari on Mac/iPad')
})

test('a renamed browser label is restored only after authenticating the same installation and owner',async t=>{
  const {tab}=browser(t)
  const identified={...owner,installationId:'installation',ownerId:'owner'}
  tab.setItem(AUTH,JSON.stringify(identified))
  const actions=[]
  let reply=identified
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    if(path==='/api/owner/browser-session')return Response.json({error:'session_required'},{status:401})
    if(path==='/api/owner/login'){
      assert.equal(JSON.parse(init.body).deviceLabel,'Chrome on Linux')
      return Response.json(reply)
    }
    if(path==='/api/owner/profiles')return Response.json([])
    if(path==='/api/owner/device'){
      assert.equal(init.headers.get('X-Portfolio-CSRF'),reply.csrf)
      actions.push(JSON.parse(init.body).deviceLabel)
      return new Response(null,{status:204})
    }
    if(path==='/api/owner/session')return new Response(null,{status:204})
    throw Error(path)
  })
  await renameOwnerDevice('Fixture notebook')
  await primaryLogout()
  reply={...identified,sessionId:'new',csrf:'new'}
  await ownerLogin('fresh',false,'Chrome on Linux')
  await primaryLogout()
  reply={...reply,installationId:'different',sessionId:'replacement'}
  await ownerLogin('fresh',false,'Chrome on Linux')
  assert.deepEqual(actions,['Fixture notebook','Fixture notebook'])
})

test('an error body from a former profile cannot expire the current session',async t=>{
  const {tab}=browser(t),started=gate(),finish=gate()
  t.mock.method(globalThis,'fetch',async()=>({ok:false,status:401,json:async()=>{
    started.open();await finish.promise;return {error:'session_required'}
  }}))
  const old=primaryJSON('/api/projects','GET')
  await started.promise
  tab.setItem(SCOPE,JSON.stringify({...base,profileId:'new-profile'}))
  finish.open()
  await assert.rejects(old,changed)
  assert.deepEqual(JSON.parse(tab.getItem(AUTH)),owner)
})

test('a retained recovery preview cannot activate after a profile switch',async t=>{
  browser(t)
  const {restoreBackup}=await import('../src/recovery-api.ts')
  const paths=[]
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    paths.push(path)
    if(path.endsWith('/inspect'))return Response.json({ticket:'reviewed'})
    if(path.endsWith('/select'))return Response.json({contextId:init.headers.get('X-Portfolio-Context'),profileId:'other',generation:'one'})
    throw Error(path)
  })
  const preview=await inspectBackup(new Blob())
  await switchPrimaryProfile('other')
  await assert.rejects(restoreBackup(preview.ticket,'name','fresh'),changed)
  assert.deepEqual(paths,['/api/recovery/inspect','/api/client-context/select'])
})

test('logout in a sibling tab fences a delayed result despite untouched local tab storage',async t=>{
  const {tab,tabs}=browser(t),peer=storage(),started=gate(),finish=gate()
  peer.setItem(AUTH,tab.getItem(AUTH))
  const original=tab.getItem(SCOPE)
  t.mock.method(globalThis,'fetch',async path=>{
    if(path==='/api/owner/session')return new Response(null,{status:204})
    return {ok:true,status:200,json:async()=>{started.open();await finish.promise;return {old:true}}}
  })
  const sibling=await import('../src/primary-client.ts?peer-logout')
  const late=primaryJSON('/api/projects','GET')
  await started.promise
  await tabs.run(peer,()=>sibling.primaryLogout())
  finish.open()
  await assert.rejects(late,changed)
  assert.equal(tab.getItem(SCOPE),original)
  assert.equal(hasPrimarySession(),false)
})

test('bootstrap outages leave queued sign-in credentials unsubmitted',async t=>{
  browser(t)
  const requests=[]
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    requests.push([path,init.body])
    return Response.json({error:'host_busy'},{status:503})
  })
  await assert.rejects(ownerLogin('never-sent'),error=>error.status===503)
  assert.deepEqual(requests,[['/api/owner/browser-session',undefined]])
})

test('64 interrupted Focus reads leave capacity for a mutation and preserve its retry identity',async t=>{
  const {tab}=browser(t),writes=[],retries=()=>JSON.parse(tab.getItem('portfolio.primary.retries')??'[]')
  let reads=0
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    const key=init.headers.get('Idempotency-Key')
    if(path==='/api/v1/focus/detail'){
      reads++
      assert.equal(key,null)
      throw new TypeError('disconnected')
    }
    assert.equal(path,'/api/v1/focus/text')
    writes.push({key,body:init.body})
    if(writes.length===1)throw new TypeError('lost reply')
    return Response.json({saved:true})
  })
  for(let i=0;i<64;i++){
    await assert.rejects(primaryJSON('/api/v1/focus/detail','POST',{focusId:String(i)}),/disconnected/)
  }
  assert.equal(reads,64)
  assert.deepEqual(retries(),[])
  const body={focusId:'f',elementId:'e',contentRevision:1,body:'retained input'}
  await assert.rejects(primaryJSON('/api/v1/focus/text','POST',body),/lost reply/)
  assert.ok(writes[0].key)
  await assert.rejects(primaryJSON('/api/v1/focus/detail','POST',{focusId:'f'}),/disconnected/)
  assert.deepEqual(retries().map(entry=>entry.id),[writes[0].key])
  assert.deepEqual(await primaryJSON('/api/v1/focus/text','POST',body),{saved:true})
  assert.deepEqual(writes[1],writes[0])
  assert.deepEqual(retries(),[])
})

test('primary JSON retry keys follow the host route, method and native command',async t=>{
  browser(t)
  let key
  t.mock.method(globalThis,'fetch',async(_path,init)=>{
    key=init.headers.get('Idempotency-Key')
    return Response.json({})
  })
  const unkeyed=[
    ['/api/projects','GET'],['/api/projects/launch','POST'],['/api/workspaces/viewport','PUT'],
    ['/api/profile','PATCH'],['/api/projects/return','POST',{discard:false}],['/api/work-target','POST',{}],
    ...['composition','detail','receipt','chart-projection','sheet-page'].map(op=>['/api/v1/focus/'+op,'POST']),
    ...['search','resolve','file'].map(op=>['/api/sources/'+op,'POST']),
    ['/api/workspaces/ink','POST'],['/api/notification-policy','POST'],['/api/sources/links','POST',{action:'inspect'}],
    ['/api/workspaces','POST',{action:'select'}],['/api/sources/relationships','POST',{action:'list'}],
    ['/api/sources/links','POST',{action:'list'}]
  ]
  const keyed=[
    ['/api/projects','POST'],['/api/projects/return','POST',{discard:true}],['/api/work-target','POST',{discard:true}],
    ['/api/workspaces','POST',{action:'create'}],['/api/timer','POST',{action:'start'}],
    ['/api/workspaces/ink','PUT'],['/api/notification-policy','PUT'],['/api/v1/focus/transfer','POST'],
    ['/api/profiles','POST']
  ]
  for(const args of unkeyed){await primaryJSON(...args);assert.equal(key,null,args.join(' '))}
  for(const args of keyed){await primaryJSON(...args);assert.ok(key,args.join(' '))}
})

test('an upgraded tab retires a matching legacy read while retaining an uncertain write',async t=>{
  const {tab}=browser(t),path='/api/v1/focus/detail',read={focusId:'f'},write={name:'fixture'}
  const pendingKey='portfolio.primary.retries',current=JSON.parse(tab.getItem(SCOPE))
  async function legacyEntry(route,body){
    const bytes=new TextEncoder().encode(JSON.stringify([owner.sessionId,current,route,'POST',body]))
    return {fingerprint:Buffer.from(await crypto.subtle.digest('SHA-256',bytes)).toString('hex'),id:crypto.randomUUID()}
  }
  const oldWrite=await legacyEntry('/api/projects',write),oldRead=await legacyEntry(path,read)
  tab.setItem(pendingKey,JSON.stringify([oldWrite,oldRead]))
  t.mock.method(globalThis,'fetch',async(route,init)=>{
    assert.equal(init.headers.get('Idempotency-Key'),route===path?null:oldWrite.id)
    return Response.json({})
  })
  await primaryJSON(path,'POST',read)
  assert.deepEqual(JSON.parse(tab.getItem(pendingKey)),[oldWrite])
  await primaryJSON('/api/projects','POST',write)
  assert.deepEqual(JSON.parse(tab.getItem(pendingKey)),[])
})

test('LAN HTTP uses authenticated host digests and preserves an uncertain retry identity',async t=>{
  const {tab}=browser(t)
  window.location.protocol='http:'
  const current=JSON.parse(tab.getItem(SCOPE))
  const path='/api/projects'
  const input={name:'Fixture Ω'}
  const keys=[]
  let digests=0
  t.mock.method(globalThis,'fetch',async(route,init)=>{
    if(route==='/api/owner/retry-digest'){
      digests++
      assert.equal(init.method,'POST')
      assert.equal(init.credentials,'same-origin')
      assert.equal(init.headers.get('X-Portfolio-CSRF'),owner.csrf)
      assert.equal(init.headers.get('Content-Type'),'application/octet-stream')
      assert.equal(init.headers.get('Idempotency-Key'),null)
      assert.equal(Buffer.from(init.body).toString('utf8'),JSON.stringify([owner.sessionId,current,path,'POST',input]))
      return Response.json({sha256:createHash('sha256').update(init.body).digest('hex')})
    }
    assert.equal(route,path)
    keys.push(init.headers.get('Idempotency-Key'))
    if(keys.length===1)throw new TypeError('Simulated interrupted response')
    return Response.json({saved:true})
  })
  await assert.rejects(primaryJSON(path,'POST',input),TypeError)
  assert.deepEqual(await primaryJSON(path,'POST',input),{saved:true})
  assert.equal(digests,2)
  assert.ok(keys[0])
  assert.equal(keys[0],keys[1])
})

test('a delayed LAN digest cannot send a mutation under a changed client context',async t=>{
  const {tab}=browser(t),body=deferredBody(t)
  window.location.protocol='http:'
  const result=primaryJSON('/api/projects','POST',{name:'fixture'})
  await body.start
  tab.setItem(SCOPE,JSON.stringify({...base,profileId:'changed-profile'}))
  body.finish({sha256:'a'.repeat(64)})
  await assert.rejects(result,changed)
  assert.deepEqual(body.calls.map(([route])=>route),['/api/owner/retry-digest'])
  assert.equal(tab.getItem('portfolio.primary.retries'),null)
})

test('LAN media import hashes raw bytes before reserving its retry identity',async t=>{
  const {tab}=browser(t)
  window.location.protocol='http:'
  const path='/api/media/import?fixture=1'
  const file=new Blob([Uint8Array.of(0,127,128,255)])
  const current=JSON.parse(tab.getItem(SCOPE))
  const expectedHash=createHash('sha256').update(Buffer.from(await file.arrayBuffer())).digest('hex')
  const controller=new AbortController()
  const digests=[]
  t.mock.method(globalThis,'fetch',async(route,init)=>{
    assert.equal(init.signal,controller.signal)
    if(route==='/api/owner/retry-digest'){
      const input=init.body instanceof Blob?await init.body.arrayBuffer():init.body
      const bytes=Buffer.from(input)
      digests.push(bytes)
      return Response.json({sha256:createHash('sha256').update(bytes).digest('hex')})
    }
    assert.equal(route,path)
    assert.equal(init.body,file)
    assert.ok(init.headers.get('Idempotency-Key'))
    return Response.json({saved:true})
  })
  await assert.rejects(primaryTransfer(path,'POST',new Blob([new ArrayBuffer(16*1024*1024+1)]),
    'application/octet-stream',response=>response.json(),controller.signal),{status:413})
  assert.equal(digests.length,0)
  assert.deepEqual(await primaryTransfer(path,'POST',file,'application/octet-stream',
    response=>response.json(),controller.signal),{saved:true})
  assert.deepEqual(digests,[Buffer.from(await file.arrayBuffer()),
    Buffer.from(JSON.stringify([owner.sessionId,current,path,'POST',expectedHash]))])
})

test('LAN HTTP defers writes while disconnected or when the host digest is unavailable',async t=>{
  const {tab}=browser(t)
  window.location.protocol='http:'
  let calls=0
  t.mock.method(globalThis,'fetch',async route=>{
    calls++
    assert.equal(route,'/api/owner/retry-digest')
    return Response.json({sha256:'invalid'})
  })
  navigator.onLine=false
  await assert.rejects(primaryJSON('/api/projects','POST',{name:'fixture'}),TypeError)
  assert.equal(calls,0)
  navigator.onLine=true
  await assert.rejects(primaryJSON('/api/projects','POST',{name:'fixture'}),{status:503,message:'retry_digest_unavailable'})
  assert.equal(calls,1)
  assert.equal(tab.getItem('portfolio.primary.retries'),null)
})

test('browser drafts last beyond the session and remain isolated and bounded',t=>{
  const {tab}=browser(t)
  const identity={...owner,installationId:'installation',ownerId:'first-owner'}
  const selected=JSON.parse(tab.getItem(SCOPE))
  let clock=Date.now()
  t.mock.method(Date,'now',()=>clock)
  tab.setItem(AUTH,JSON.stringify(identity))
  const drafts=createPersistentDraftStorage(selected,'experiences')
  drafts.setItem('editor','unapplied fixture')
  assert.equal(previousWorkHasLocalDrafts(selected),true)
  assert.throws(()=>drafts.setItem('editor','x'.repeat(512*1024)),/size limit/)
  assert.equal(drafts.getItem('editor'),'unapplied fixture')
  tab.removeItem(AUTH)
  assert.throws(()=>drafts.getItem('editor'),/ownership/)
  assert.equal(previousWorkHasLocalDrafts(selected),false)
  tab.setItem(AUTH,JSON.stringify({...identity,sessionId:'new-session'}))
  assert.equal(createPersistentDraftStorage(selected,'experiences').getItem('editor'),'unapplied fixture')

  for(const [field,value] of [['profileId','other-profile'],['contextId','other-context']]){
    const next={...selected,[field]:value}
    tab.setItem(SCOPE,JSON.stringify(next))
    assert.throws(()=>drafts.getItem('editor'),/ownership/)
    assert.equal(createPersistentDraftStorage(next,'experiences').getItem('editor'),null)
    assert.equal(previousWorkHasLocalDrafts(next),false)
  }
  tab.setItem(SCOPE,JSON.stringify(selected))
  for(const [field,value] of [['installationId','other-installation'],['ownerId','other-owner']]){
    tab.setItem(AUTH,JSON.stringify({...identity,[field]:value}))
    assert.throws(()=>drafts.getItem('editor'),/ownership/)
    assert.equal(createPersistentDraftStorage(selected,'experiences').getItem('editor'),null)
  }
  tab.setItem(AUTH,JSON.stringify(identity))
  assert.equal(createPersistentDraftStorage(selected,'projects').getItem('editor'),null)
  draftStorageFill(selected)
  assert.throws(()=>drafts.setItem('extra','x'.repeat(250*1024)),/storage is full/)
  clock+=31*24*60*60*1000
  assert.equal(drafts.getItem('editor'),null)
  drafts.setItem('editor','fresh fixture')
  assert.equal(drafts.getItem('editor'),'fresh fixture')
})

function draftStorageFill(owner){
  const drafts=createPersistentDraftStorage(owner,'projects')
  for(let i=0;i<4;i++)drafts.setItem('fixture-'+i,'x'.repeat(250*1024))
}

test('confirmed workspace discard erases only its local draft namespaces',async t=>{
  const {tab}=browser(t)
  tab.setItem(AUTH,JSON.stringify({...owner,installationId:'installation',ownerId:'owner'}))
  const original=JSON.parse(tab.getItem(SCOPE))
  createPersistentDraftStorage(original,'quick-note').setItem('note','fixture')
  createPersistentDraftStorage(original,'projects').setItem('text','fixture')
  const sibling={...original,contextId:'other-context'}
  tab.setItem(SCOPE,JSON.stringify(sibling))
  const other=createPersistentDraftStorage(sibling,'experiences')
  other.setItem('editor','preserved fixture')
  let failure=true
  t.mock.method(globalThis,'fetch',async()=>{
    if(failure)return Response.json({error:'scope_denied'},{status:403})
    return new Response(null,{status:204})
  })
  const discard=()=>forgetInactiveContext(original.contextId,'fresh',()=>discardPreviousWorkDrafts(original))
  await assert.rejects(discard(),{status:403})
  assert.equal(previousWorkHasLocalDrafts(original),true)
  failure=false
  assert.equal(await discard(),true)
  assert.equal(previousWorkHasLocalDrafts(original),false)
  assert.equal(other.getItem('editor'),'preserved fixture')
})
