import test from 'node:test'
import assert from 'node:assert/strict'
import {build} from 'vite'
import {parse} from 'svelte/compiler'
import {readFileSync} from 'node:fs'
import {categories, root, view, activationTarget, move, choose, open, back, boundKey, isTextEntry, keyAction, navigationLabels} from '../src/navigation.ts'

test('category and row travel is bounded at both ends', () => {
  let at = root(0)
  assert.equal(move(at, 'ArrowLeft'), at)
  for (const [index, category] of categories.entries()) {
    assert.deepEqual(at, root(index))
    assert.equal(move(at, 'ArrowUp'), at)
    for (const entry of category.entries.slice(1)) {
      at = move(at, 'ArrowDown')
      assert.equal(view(at).selected, entry)
    }
    assert.equal(move(at, 'ArrowDown'), at)
    at = move(at, 'ArrowRight')
  }
  assert.equal(at.category, categories.length - 1)
  assert.equal(move(at, 'ArrowRight'), at)
  assert.deepEqual(move(at, 'ArrowLeft'), root(categories.length - 2))
})

test('activating the Session row enters the panel and a held Enter cannot trigger its focused button', () => {
  const at = move(root(0),'ArrowDown')
  assert.equal(view(at).selected.label,'Session')
  assert.equal(activationTarget(at),'panel')
  assert.equal(keyAction({key:'Enter',repeat:true},false,false,false),'consume')
  assert.equal(keyAction({key:'Enter'},false,false,false),undefined)
})
test('Experience Columns preserve hierarchy while Notes keeps bodies outside the rail', async () => {
  const {experienceIndex}=await import('../src/directories.ts')
  const entries=[
    ['first','','directory'],['loose','','text'],['url','','url'],['root','','directory'],
    ['note','root','text'],['child','root','directory'],['empty','root','directory']
  ].map(([id,parent,kind])=>({id,parent,kind,label:id,body:''}))
  for(const scope of ['notes','skills','interests']){
    const index=experienceIndex({entries,revision:1},scope)
    assert.deepEqual(index.roots.map(t=>t.icon),scope==='notes'?['directory','directory']:['directory','text','url','directory'])
    const start=root(categories.findIndex(c=>c.label.toLowerCase()===scope))
    const catalog=categories.map((c,i)=>i===start.category?{...c,entries:index.roots}:c)
    const branch=choose(start,index.roots.length-1,catalog)
    const contents=open(branch,catalog)
    const children=view(contents,catalog).entries
    assert.deepEqual(children.map(x=>x.id),scope==='notes'?['child','empty']:['note','child','empty'])
    const empty=choose(contents,children.length-1,catalog)
    const inside=open(empty,catalog)
    assert.equal(move(inside,'ArrowDown',catalog),inside)
    assert.deepEqual(back(inside),empty)
    assert.deepEqual(back(empty),branch)
  }
})

test('keyboard ownership preserves literal typing, browser shortcuts and native control activation', () => {
  const dispatch = (event, text=false, overlay=false, menu=true) => keyAction(event,text,overlay,menu)
  for (const key of ['/', 'ArrowLeft', 'ArrowDown', 'Enter', 'Tab']) assert.equal(dispatch({key},true),undefined)
  assert.equal(dispatch({key:'Escape'},true),'cancelEdit')
  for (const flag of ['altKey','ctrlKey','metaKey','isComposing','defaultPrevented','shiftKey']) {
    assert.equal(dispatch({key:'ArrowRight',[flag]:true}),undefined)
  }
  assert.equal(dispatch({key:'Enter'},false,false,false),undefined)
  assert.equal(dispatch({key:'Enter'}),'activate')
  assert.equal(dispatch({key:'Enter',repeat:true}),'consume')
  assert.equal(dispatch({key:'/',repeat:true}),'consume')
  assert.equal(dispatch({key:'/'}),'toggle')
  assert.equal(dispatch({key:'ArrowDown',repeat:true}),'move')
  assert.equal(dispatch({key:'Escape'}),'back')
  assert.equal(dispatch({key:'Escape'},false,true),'returnMenu')
  assert.equal(dispatch({key:'ArrowDown'},false,true),undefined)
  assert.equal(dispatch({key:'ArrowRight'},false,true),'overlayMove')
  assert.equal(dispatch({key:'Tab'},false,true),undefined)
})
test('profile bindings drive both axes, activation and overlay while inputs retain literal keys', () => {
  const bindings={ArrowLeft:'h',ArrowRight:'l',ArrowUp:'k',ArrowDown:'j',Enter:'a',Escape:'b','/':'o'}
  const dispatch=(key,text=false,overlay=false,menu=true)=>keyAction({key},text,overlay,menu,boundKey(key,bindings))
  assert.equal(boundKey('ArrowRight',bindings),'')
  assert.equal(dispatch('ArrowRight'),undefined)
  assert.equal(move(root(0),boundKey('l',bindings)).category,1)
  assert.equal(dispatch('o'),'toggle')
  assert.equal(dispatch('h',false,true),'overlayMove')
  assert.equal(dispatch('b',false,true),'returnMenu')
  assert.equal(dispatch('a'),'activate')
  assert.equal(dispatch('a',false,false,false),'control')
  for(const key of Object.values(bindings))assert.equal(dispatch(key,true),undefined)
})
test('creation choices own navigation and dismiss without moving the rail',()=>{
  const action=(key,logical=key,text=false,extra={})=>keyAction({key,...extra},text,false,false,logical,true)
  assert.equal(action('j','ArrowDown'),'moveCreation')
  assert.equal(action('ArrowUp'),'moveCreation')
  for(const key of ['ArrowLeft','ArrowRight']) assert.equal(action(key),'consume')
  assert.equal(action('Escape',''),'cancelCreation')
  assert.equal(action('b','Escape'),'cancelCreation')
  assert.equal(action('Escape','',true),'cancelCreation')
  assert.equal(action('Escape','',false,{repeat:true}),'consume')
  for(const key of ['Tab','Enter',' '])assert.equal(action(key),undefined)
  for(const key of ['ArrowUp','ArrowLeft','Enter','/'])assert.equal(action(key,key,true),undefined)
  assert.equal(action('b','Escape',true),undefined)
  assert.equal(action('ArrowDown','ArrowDown',false,{ctrlKey:true}),undefined)
})

test('compiled sign-in and authenticated menu render offline with escaped profile content',async()=>{
  const bundle=await build({logLevel:'error',ssr:{noExternal:true},build:{ssr:'test/render.ts',write:false,minify:false}})
  const chunk=bundle.output.find(x=>x.type==='chunk' && x.isEntry)
  const rendered=await import('data:text/javascript;base64,'+Buffer.from(chunk.code).toString('base64'))
  assert.match(rendered.initial(),/One-time code/)
  assert.match(rendered.primaryAccess(),/Owner password/)
  assert.doesNotMatch(rendered.primaryAccess(),/One-time code/)
  assert.match(rendered.primaryAccess(),/<label class="remember[^"]*"><input type="checkbox"[^>]*> <span>Remember this browser/)
  assert.doesNotMatch(rendered.primaryAccess(false,false),/Remember this browser/)
  assert.match(rendered.primaryAccess(true),/&lt;Profile/)
  assert.match(rendered.primaryAccess(true),/Continue previous work/)
  assert.match(rendered.primaryAccess(true),/Start new workspace/)
  const emptyChooser=rendered.primaryAccess('empty',true)
  assert.match(emptyChooser,/No profiles are currently available\./)
  assert.match(emptyChooser,/<button>Refresh profiles<\/button>/)
  assert.match(emptyChooser,/Continue previous work/)
  assert.doesNotMatch(emptyChooser,/Owner password|Start new workspace/)
  assert.match(rendered.primaryAccess('empty',false,true),/<button disabled>Refresh profiles<\/button>/)
  assert.doesNotMatch(rendered.primaryAccess(true),/Refresh profiles/)
  assert.match(rendered.primarySessions(),/Sign out all browsers/)
  assert.match(rendered.initial(), /Licensing and operating guidance/)
  assert.match(rendered.initial(), /Complete Apache License, Version 2.0/)
  assert.match(rendered.initial(), /END OF TERMS AND CONDITIONS/)
  assert.match(rendered.initial(), /APPENDIX: How to apply the Apache License to your work/)
  assert.match(rendered.initial(), /href="\/assets\/licenses.md"/)
  assert.match(rendered.initial(), /backup archives in private storage/i)
  assert.doesNotMatch(rendered.initial(), /Accept agreement|Decline/)
  assert.match(rendered.sourcePicker(), /&lt;Measurements/)
  assert.match(rendered.sourcePicker(), /Exact qualified ID/)
  assert.match(rendered.sourcePicker(), /Filter by attribute/)
  assert.doesNotMatch(rendered.sourcePicker(), /<form/)
  assert.match(rendered.sourcePicker(true), /Filename or folder name/)
  assert.doesNotMatch(rendered.sourcePicker(true), /Filter by attribute|Exact qualified ID/)
  assert.match(rendered.overlay(), /Shortcuts/)
  assert.match(rendered.overlay(), /Countdown/)
  assert.match(rendered.recovery(true),/>Review backup…</)
  assert.match(rendered.recovery(true),/>Review rollback…</)
  assert.match(rendered.recovery(false),/>Download backup</)
  assert.match(rendered.recovery(false),/unencrypted personal data/)
  assert.doesNotMatch(rendered.recovery(false),/>Review (backup|rollback)…</)
  assert.match(rendered.profiles('<example>'), /&lt;example.*\(active\)/)
  assert.match(rendered.preferences('Keyboard'), /Restore default bindings/)
  assert.equal([...rendered.preferences('Keyboard').matchAll(/<select\b/g)].length,7)
  assert.match(rendered.preferences('Notifications'),/type="time"[^>]*value="09:00"/)
  const reference=rendered.milestoneReference('ready')
  assert.match(reference,/Repair Project · Complete/)
  assert.match(reference,/>Open source Project</)
  assert.match(reference,/>Remove reference…</)
  assert.doesNotMatch(reference,/>Edit</)
  assert.match(rendered.milestoneReference('ready',true),/This Milestone is missing/)
  assert.match(rendered.milestoneReference('unavailable'),/Could not check this Milestone/)
  const alertList=rendered.alerts()
  const alertPreferences=rendered.alerts(true)
  assert.match(alertPreferences,/Show alerts in this browser/)
  assert.match(alertPreferences,/> Profile reminders</)
  assert.match(alertPreferences,/> Project alerts</)
  assert.match(alertPreferences,/> Countdown alerts</)
  assert.match(alertList,/Profile · Reminder/)
  assert.match(alertList,/>Open Reminders</)
  assert.match(alertList,/Repair Project · Milestone/)
  assert.match(alertList,/Repair Project · List item/)
  assert.equal((alertList.match(/>Open source</g)??[]).length,2)
  const sharedAlerts=rendered.sharedAlerts()
  assert.match(sharedAlerts,/3 unacknowledged alerts across browsers/)
  assert.match(sharedAlerts,/Show alerts in this browser/)
  assert.match(sharedAlerts,/Acknowledge Call/)
  assert.match(sharedAlerts,/>Acknowledged<\/span>/)
  assert.match(sharedAlerts,/>Open countdown</)
  assert.equal((sharedAlerts.match(/>Acknowledge for all browsers</g)??[]).length,1)
  assert.match(sharedAlerts,/Play a sound for new visible alerts/)
  assert.doesNotMatch(sharedAlerts,/Enable sound in this tab/)
  assert.match(rendered.sharedAlerts(true),/Enable sound in this tab/)
  assert.match(rendered.preferences('Overlay'), /type="checkbox"[^>]*checked/)
  const notes=rendered.note()
  for(const text of ['First.','New note','Edited '])assert.ok(notes.includes(text))
  assert.doesNotMatch(notes,/Consumer title|Awaiting filing|migration|Entry type/)
  const migration=rendered.note(true)
  for(const text of ['Resolve earlier Notes migration','Original title: Consumer title','File in selected directory'])assert.ok(migration.includes(text))
  assert.doesNotMatch(rendered.note(true,true),/<details|File in selected directory/)
  assert.match(rendered.creationControl('notes'),/aria-label="New directory"[^>]*>\+</)
  for(const tree of ['skills','interests']){
    const control=rendered.creationControl(tree)
    assert.match(control,/class="column-create compact"/)
    assert.match(control,/aria-label="Create entry"[^>]*aria-expanded="false"[^>]*>\+</)
    assert.doesNotMatch(control,/Create directory|Add URL reference|Create text entry/)
  }
  const folder=rendered.skill('folder')
  const rows=[...folder.matchAll(/<button aria-label="([^"]+)"/g)].map(match=>match[1])
  assert.deepEqual(rows,['Guide, link','Resources, directory','Observations, text'])
  assert.match(folder,/&lt;literal/)
  assert.doesNotMatch(folder,/Loose body|href=|Open external link/)
  assert.match(rendered.skill('link','folder'),/>Open external link</)
  assert.doesNotMatch(rendered.skill('unsafe'),/href=|Open external link/)
  assert.match(rendered.skill('loose'),/Loose body/)
  assert.match(rendered.skill('nested','folder'),/This directory is empty/)
  assert.match(rendered.skill('','nested'),/This directory is empty/)
  const typedRail=rendered.rail('options',1,false,true)
  assert.match(typedRail,/aria-label="A, directory"/)
  assert.match(typedRail,/>A<\/span>/)
  assert.match(typedRail,/aria-label="C, link"/)
  const idleRail=rendered.rail('options',1,true)
  assert.match(idleRail,/rail options idle/)
  assert.match(idleRail,/tile above surrounding/)
  assert.doesNotMatch(rendered.rail('categories',1,true),/categories idle/)
  assert.equal((idleRail.match(/class="entry-icon"/g)??[]).length,6)
  assert.match(rendered.note(),/&lt;literal/)
  assert.match(rendered.reminder(false),/>Complete</)
  assert.match(rendered.reminder(true),/>Reopen</)
  assert.match(rendered.reminder(true),/&lt;private/)
  const html=rendered.menu('<example>')
  assert.doesNotMatch(html,/Directional navigation|Previous option|Next option/)
  for(const category of categories)assert.ok(html.includes('>'+category.label+'<'))
  assert.doesNotMatch(html,/Persistent Overlay/)
  const projects=rendered.menu('Example','projects','listed')
  assert.match(projects,/<h2[^>]*>Existing Project<\/h2>/)
  assert.match(projects,/Back to selection: Inner/)
  assert.match(projects,/aria-label="Create in Projects"/)
  assert.match(projects,/>Open Project</)
  assert.doesNotMatch(projects,/Choose a Project|Persistent Overlay/)
  const unlisted=rendered.menu('Example','projects','initiated')
  assert.match(unlisted,/<h2[^>]*>Outer<\/h2>/)
  assert.match(unlisted,/>Open folder</)
  assert.match(unlisted,/<button disabled>Delete folder/)
  assert.doesNotMatch(unlisted,/initiated|Choose a Project|Open Project/)
  const restoredFolder=rendered.menu('Example','projects','','inner')
  assert.match(restoredFolder,/Back to selection: Inner/)
  assert.match(restoredFolder,/>Open Project</)
  const initiatedOverlay=rendered.overlay(true,'initiated')
  assert.equal((initiatedOverlay.match(/aria-label="Persistent Overlay"/g)??[]).length,1)
  for(const label of ['Menu','Quick Note','Settings'])assert.ok(initiatedOverlay.includes(`>${label}</button>`))
  const reminderTarget=rendered.menu('Example','reminders','','','due-fixture')
  assert.match(reminderTarget,/<h2[^>]*>Profile reminder target<\/h2>/)
  assert.match(reminderTarget,/Back to selection: Upcoming/)
  const missingReminder=rendered.menu('Example','reminders','','','missing')
  assert.match(missingReminder,/<h2[^>]*>Upcoming<\/h2>/)
  assert.match(rendered.menu('Example','skills'),/<h2[^>]*>Skills<\/h2>/)
  const overlaySettings=rendered.menu('Example','settings')
  assert.match(overlaySettings,/<h2[^>]*>Overlay<\/h2>.*Show shortcut hints/s)
  assert.doesNotMatch(overlaySettings,/Supplied Project library/)
  for(const projectId of ['', 'project']){
    const overlay=rendered.overlay(true,projectId)
    assert.equal((overlay.match(/aria-label="Persistent Overlay"/g)??[]).length,1)
    assert.match(overlay,/aria-haspopup="dialog"[^>]*>Data Management</)
    assert.match(overlay,/aria-haspopup="dialog"[^>]*>Quick Note</)
    assert.ok(overlay.includes('class="shortcut">/ Overlay'))
    assert.doesNotMatch(rendered.overlay(false,projectId), /class="shortcut"/)
  }
  const composer=rendered.quickNote('nested')
  assert.match(composer,/<dialog[^>]*aria-labelledby="quick-note-title"/)
  assert.match(composer,/value="nested" selected>Home › &lt;Travel></)
  assert.match(composer,/>Default destination</)
  assert.match(composer,/>Clear default</)
  assert.doesNotMatch(composer,/Existing note|Directory unavailable/)
  assert.match(rendered.quickNote('missing'),/Choose a replacement destination before saving/)
  assert.match(rendered.quickNote('missing'),/disabled[^>]*>Save note</)
  assert.match(rendered.quickNote('',false),/Create a directory in Notes/)
  assert.ok(html.includes('&lt;example'))
  assert.ok(!html.includes('<example>'))
  const reminderLabels=categories.find(category=>category.label==='Reminders').entries.map(entry=>entry.label)
  for(const index of reminderLabels.keys()){
    const [buttons,frame]=rendered.rail('options',index,false,true,reminderLabels).split('class="selection-frame"')
    for(const label of reminderLabels){
      assert.ok(buttons.includes(`>${label}</span>`))
      assert.ok(frame.includes(`>${label}</span>`))
    }
  }
  for (const axis of ['categories','options']) {
    for (const index of [0,1,2]) {
      const rail = rendered.rail(axis,index)
      const buttons = [...rail.matchAll(/<button\b([^>]*)>/g)].map(match => match[1])
      assert.equal(buttons.length,3)
      assert.equal(buttons.filter(attrs => attrs.includes('aria-current="true"')).length,1)
      assert.ok(buttons[index].includes('tabindex="0"'))
      assert.match(rail, /class="selection-frame" aria-hidden="true"/)
      buttons.forEach((attrs, i) => assert.match(attrs, new RegExp('--offset:\\s*'+(i-index)+'(?:;|")')))
    }
  }
})

test('rail geometry anchors both frames and reserves a stationary gap for Notes creation',()=>{
  const css=readFileSync(new URL('../src/menu.css',import.meta.url),'utf8')
  const rule=selector=>{
    const start=css.indexOf('\n'+selector+' {')+1
    assert.ok(start>0,selector)
    return css.slice(start+selector.length+2,css.indexOf('}',start)).trim()
  }
  assert.match(rule('.rail .tile'),/padding:0 \.25rem/)
  assert.match(css,/grid-template-rows:auto max-content/)
  assert.match(rule('.rail .tile,.selection-frame'),/left:var\(--x\);top:var\(--y\)/)
  assert.match(rule('.categories'),/--x:var\(--anchor\)/)
  assert.match(rule('.context'),/margin:0 1rem 0 var\(--anchor\)/)
  assert.match(rule('.options'),/--x:0px;--y:calc\(var\(--lift\) \+ var\(--gap\)\)/)
  assert.match(rule('.options .above'),/var\(--crossing\) \+ var\(--gap\)/)
  assert.match(rule('.options .tile'),/var\(--offset\).*var\(--skip,0px\)/)
  const optionPadding=Number(rule('.options .tile').match(/padding-inline:([.\d]+)rem/)?.[1])*16
  const optionWidth=1024*.11-.4*16
  // Native button borders and the frame's borders each take 2 px.
  const labelWidth=optionWidth-2*optionPadding-2
  const measuredWidths={Upcoming:77.73,Unscheduled:98.59,Completed:82.41,'Display name':101.56}
  for(const [label,width] of Object.entries(measuredWidths)){
    assert.ok(labelWidth>=width,`${label} fits in both option copies at 1024 CSS px`)
  }
  assert.match(rule('.tile-label'),/overflow:hidden;overflow-wrap:anywhere;.*-webkit-line-clamp:2/)
  assert.match(rule('.categories .tile-label'),/-webkit-line-clamp:1/)
  assert.match(rule('.column-create.compact'),/position:absolute;top:0;left:0;.*height:var\(--gap\)/)
  assert.equal(rule('.options.idle .surrounding .tile-label'),'opacity:0')
  assert.match(rule('.workspace'),/overflow:clip/)
  assert.match(rule('.workspace article'),/overflow:auto/)

  // Both copies share a two-line option budget and a one-line category budget.
  const rem=16
  const clamp=(min,value,max)=>Math.min(max,Math.max(min,value))
  for (const height of [493,600,800/1.25,700,800,1080]){
    const categoryIcon=clamp(1.45*rem,.04*height,2*rem)
    const optionIcon=height>=760?1.25*rem:rem
    const categoryContent=categoryIcon+(1.15+.16)*rem+2
    const optionContent=optionIcon+(2*1.05*.9+.16)*rem+2
    const optionHeight=clamp(3.5*rem,.08*height,5.1*rem)-.3*rem
    assert.ok(optionHeight>=optionContent,`two-line option label fits at ${height} CSS px`)
    assert.ok(3.7*rem>=categoryContent,`category label fits at ${height} CSS px`)
  }
  assert.match(rule('.options'),/height:calc\(100% \+ var\(--lift\)\)/)
  assert.match(rule('.persistent-overlay'),/flex-wrap:nowrap/)
  assert.match(rule('.rail:has(> .tile[aria-current]:focus-visible) .selection-frame'),/outline:/)
})

test('launch rejection and a late unauthorized response preserve the rotated credential', async t => {
  const {unlock, switchProfile, readProfile, hasSession} = await import('../src/api.ts')
  const storage = new Map()
  t.mock.method(globalThis, 'fetch')
  // Node has no browser tab session. Install a test-local Storage equivalent.
  const previous = Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{
    getItem:k=>storage.get(k) ?? null, setItem:(k,v)=>storage.set(k,v), removeItem:k=>storage.delete(k)
  }})
  t.after(()=>{if(previous) Object.defineProperty(globalThis,'sessionStorage',previous); else delete globalThis.sessionStorage})
  const response=(data,status=200)=>Response.json(data,{status})
  fetch.mock.mockImplementationOnce(()=>response({token:'first'}))
  await unlock('synthetic')
  fetch.mock.mockImplementationOnce((_,init)=>{
    assert.equal(init.headers.has('Authorization'),false)
    return response({error:'launch_denied'},401)
  })
  await assert.rejects(unlock('replay'),/launch_denied/)
  assert.ok(hasSession())
  let finish
  fetch.mock.mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve}))
  const pending=readProfile()
  fetch.mock.mockImplementationOnce(()=>response({token:'replacement'}))
  await switchProfile('fixture')
  finish(response({error:'session_required'},401))
  await assert.rejects(pending,/session_required/)
  fetch.mock.mockImplementationOnce((_,init)=>{
    assert.equal(init.headers.get('Authorization'),'Bearer replacement')
    return response({error:'session_required'},401)
  })
  await assert.rejects(readProfile(),/session_required/)
  assert.equal(hasSession(),false)
})

test('consumer trees keep stable parent selections across rename, move and sibling order changes', async () => {
  const {directoryIndex,restore,externalHref}=await import('../src/directories.ts')
  const skills=categories.findIndex(c=>c.label==='Skills')
  const interests=categories.findIndex(c=>c.label==='Interests')
  assert.deepEqual(categories[skills].entries,[])
  assert.deepEqual(categories[interests].entries,[])
  const row=(id,parent,kind,label)=>({id,parent,kind,label,body:''})
  const rows=[row('a','','directory','Same'),row('b','','directory','Same'),row('c','b','directory','Child'),row('n','c','text','Note')]
  const tree=directoryIndex({revision:1,entries:rows})
  const catalog=categories.map((c,i)=>i===skills?{...c,entries:tree.roots}:c)
  const branch=choose(root(skills),1,catalog)
  const child=open(branch,catalog)
  const leaf=move(child,'ArrowRight',catalog)
  assert.equal(view(leaf,catalog).selected.id,'n')
  assert.deepEqual(move(leaf,'ArrowLeft',catalog),child)
  assert.deepEqual(back(child),branch)
  const cursor={id:'n',parents:['b','c'],row:0}
  const changed=directoryIndex({revision:2,entries:[rows[1],rows[0],{...rows[2],parent:'a',label:'Renamed'},rows[3]]})
  assert.deepEqual(restore(cursor,changed),[1,0,0])
  const deleted=directoryIndex({revision:3,entries:rows.slice(0,3)})
  assert.deepEqual(restore(cursor,deleted),[1,0,0])
  assert.equal(view({category:skills,path:restore(cursor,deleted)},categories.map((c,i)=>i===skills?{...c,entries:deleted.roots}:c)).selected,undefined)
  for(const unsafe of ['javascript:alert(1)','file:///etc/hosts','https://user:pass@example.org','/local'])assert.equal(externalHref(unsafe),undefined)
  assert.equal(externalHref('https://example.org/path'),'https://example.org/path')
})

test('Notes opens empty and Reminders restores a selected record in its new group', async () => {
  const {reminderIndex}=await import('../src/reminders.ts')
  const {restore}=await import('../src/directories.ts')
  assert.deepEqual(categories.find(c=>c.label==='Notes').entries,[])
  const record={id:'id',title:'Call',completed:false,due:null}
  const group=categories.findIndex(c=>c.label==='Reminders')
  const tree=reminderIndex([record])
  const catalog=categories.map((c,i)=>i===group?{...c,entries:tree.roots}:c)
  const folder=move(root(group),'ArrowDown',catalog)
  const inside=open(folder,catalog)
  assert.equal(view(inside,catalog).selected.id,'id')
  assert.deepEqual(back(inside),folder)
  const cursor={id:'id',parents:['Unscheduled'],row:0}
  assert.deepEqual(restore(cursor,reminderIndex([{...record,due:0}])),[0,0])
  assert.deepEqual(restore(cursor,reminderIndex([{...record,completed:true}])),[2,0])
})

test('navigation reveals labels immediately and resets the five-second deadline',t=>{
  t.mock.timers.enable({apis:['setTimeout']})
  let idle=true
  const labels=navigationLabels(value=>idle=value)
  labels.activity()
  assert.equal(idle,false)
  for(let i=0;i<3;i++){
    t.mock.timers.tick(4999)
    assert.equal(idle,false)
    labels.activity()
  }
  t.mock.timers.tick(4999)
  assert.equal(idle,false)
  t.mock.timers.tick(1)
  assert.equal(idle,true)
  labels.activity()
  assert.equal(idle,false)
  labels.dispose()
  t.mock.timers.tick(5000)
  assert.equal(idle,false)
})

test('Quick Note commits to the explicit destination and retries a failed refresh without rewriting',async t=>{
  const {writeDirectory,setQuickNoteDestination,readDirectory}=await import('../src/api.ts')
  const {commitQuickNote,refreshQuickNote}=await import('../src/quick-note.ts')
  const previous=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=> 'synthetic'}})
  t.after(()=>{if(previous)Object.defineProperty(globalThis,'sessionStorage',previous);else delete globalThis.sessionStorage})
  const calls=[]
  let failRefresh=true
  t.mock.method(globalThis,'fetch',async (path,init)=>{
    assert.equal(path,'/api/directories/notes')
    assert.equal(init.headers.get('Authorization'),'Bearer synthetic')
    if(init.method==='POST'){
      calls.push(JSON.parse(init.body))
      return Response.json({id:'snow'})
    }
    calls.push('refresh')
    if(failRefresh)throw new Error('Unavailable')
    return Response.json({revision:8,quickNoteDestination:'different-default',entries:[]})
  })
  const refresh=async()=>{await readDirectory('notes')}
  const expired=()=>assert.fail('Session should remain active')
  const change={action:'create',kind:'text',parent:'chosen-folder',body:'First sentence. More.'}
  assert.equal(await commitQuickNote(()=>writeDirectory('notes',7,change),refresh,expired),'refresh-needed')
  failRefresh=false
  assert.equal(await refreshQuickNote(refresh,expired),true)
  assert.equal(await commitQuickNote(()=>setQuickNoteDestination(8,''),refresh,expired),'saved')
  assert.deepEqual(calls,[
    {...change,revision:7},'refresh','refresh',
    {action:'setQuickNoteDestination',revision:8,id:''},'refresh'
  ])
})

test('Quick Note refreshes conflicts and invalid destinations without retrying the draft',async()=>{
  const {RequestError}=await import('../src/api.ts')
  const {commitQuickNote}=await import('../src/quick-note.ts')
  let attempts=0
  let refreshes=0
  let expirations=0
  const refresh=async()=>{refreshes++}
  const expired=()=>{expirations++}
  for(const [status,result] of [[409,'conflict'],[400,'invalid'],[401,'expired'],[503,'failed']]){
    const commit=async()=>{attempts++;throw new RequestError(status,'synthetic')}
    assert.equal(await commitQuickNote(commit,refresh,expired),result)
  }
  assert.equal(attempts,4)
  assert.equal(refreshes,2)
  assert.equal(expirations,1)
})

test('ordinary Notes editors stay keyed to the folder and records across Quick Note refreshes',async()=>{
  const {directoryIndex,noteVersion}=await import('../src/directories.ts')
  const folder={id:'folder',kind:'directory',parent:'',label:'Folder',body:''}
  const note={id:'original',kind:'text',parent:folder.id,label:'Original.',body:'Original.'}
  const added={...note,id:'quick',label:'Quick.',body:'Quick.'}
  const before=directoryIndex({revision:4,entries:[folder,note]})
  const refreshed=directoryIndex({revision:5,entries:[folder,note,added]})
  assert.equal(refreshed.nodes.get(added.id).record.body,'Quick.')
  assert.equal(noteVersion(refreshed.nodes.get(note.id).record),noteVersion(before.nodes.get(note.id).record))
  for(const changed of [{...note,body:'Edited elsewhere.'},{...note,parent:'another-folder'},undefined]){
    assert.notEqual(noteVersion(changed),noteVersion(note))
  }

  // Inspect the actual template key that controls the live editor lifetime.
  const source=readFileSync(new URL('../src/SystemMenu.svelte',import.meta.url),'utf8')
  const template=parse(source,{modern:true}).fragment
  function findNotesKeys(node,keys=[]){
    if(!node || typeof node!=='object')return
    if(node.type==='Component' && node.name==='NotesContent')return keys
    const enclosing=node.type==='KeyBlock'?[...keys,source.slice(node.expression.start,node.expression.end)]:keys
    for(const [field,child] of Object.entries(node)){
      if(field==='parent')continue
      const found=findNotesKeys(child,enclosing)
      if(found)return found
    }
  }
  assert.deepEqual(findNotesKeys(template),['folder'])
})

test('Overlay wires synchronous Project entry before shortcut focus and Quick Note activation',()=>{
  const source=readFileSync(new URL('../src/PersistentOverlay.svelte',import.meta.url),'utf8')

  // Guard the actual Svelte wiring as well as the offline visit behavior.
  assert.match(source,/overlayVisit\(\(\)=>onEnterOverlay\?\.\(\)\)/)
  assert.match(source,/function enterOverlay\(\)\{\s*visit\.enter\(\)/)
  assert.match(source,/onkeydown=\{navigate\}/)
  assert.match(source,/enterOverlay\(\);home\.focus\(\)/)
  assert.match(source,/onpointerdown=\{pointerEntry\}/)
  assert.match(source,/event\.button===0.*button:not\(:disabled\).*enterOverlay\(\)/)
  assert.match(source,/onfocusin=\{\(\)=>\{visit\.enter\(\);active=true\}\}/)
  assert.match(source,/function activate\(action:.*\)\{\s*if\(busy \|\| locationPending\)return\s*enterOverlay\(\)\s*action\(\)/)
  assert.match(source,/onclick=\{\(\)=>activate\(\(\)=>\{surface='note'\}\)\}/)
})

test('Overlay entry synchronously cancels a Project preview once per visit',async()=>{
  const {overlayVisit}=await import('../src/navigation.ts')
  let preview
  let cancellations=0
  const visit=overlayVisit(()=>{
    preview=undefined
    cancellations++
  })

  for(const path of ['shortcut','tab','pointer','direct Quick Note']){
    preview={x:24,y:32}
    const before=cancellations
    visit.enter()
    assert.equal(preview,undefined,`${path} cancels before transfer`)
    visit.enter() // The same visit may also emit focusin or click.
    assert.equal(cancellations,before+1)
    visit.leave()
  }
})

test('Project creation submits the containing folder without a separate launch',()=>{
  const source=readFileSync(new URL('../src/ProjectCreation.svelte',import.meta.url),'utf8')
  assert.match(source,/await createProject\(name,parent\)/)
  assert.match(source,/writeProjectFolder\(\{action:'create',parentId:parent,name\}\)/)
  assert.doesNotMatch(source,/launch\(/)
})

test('Quick Note resumes the current Project and Overlay exits use the shared departure guard',()=>{
  const source=file=>readFileSync(new URL('../src/'+file,import.meta.url),'utf8')
  const overlay=source('PersistentOverlay.svelte')
  const app=source('App.svelte')
  const quickNote=source('QuickNote.svelte')

  assert.match(overlay,/async function finishSurface\(resume=true\)\{\s*surface=''\s*await tick\(\)\s*visit\.leave\(\)\s*if\(resume && footer\?\.isConnected\)onResumeEnvironment\(\)/)
  assert.match(overlay,/function navigate\(event:KeyboardEvent\)\{\s*if\(surface\)return/)
  assert.match(quickNote,/function protectKeys\(event:KeyboardEvent\)\{\s*event\.stopPropagation\(\)/)
  assert.match(app,/function resumeEnvironment\(\)\{\s*if\(projectView\)projectView\.focusEnvironment\(\)/)
  assert.match(app,/onResumeEnvironment=\{resumeEnvironment\}\s+unfinishedProject=\{!!currentProject\?\.initiated\} onMenu=\{discardConfirmed=>showMenu\('restore',discardConfirmed\)\} onSettings=\{\(\)=>showMenu\('settings'\)\}/)

  const departure=app.slice(app.indexOf('async function showMenu('),app.indexOf('// Reconcile after'))
  assert.match(departure,/await guardDeparture\(target==='settings'\?'settings':'menu'/)
  assert.match(departure,/if\(discard && !discardConfirmed\)\{[\s\S]*?if\(!window\.confirm\([^\n]+\)\)return\s*\}\s*const environment=await returnFromProject\(snapshot\.environment,discard,reminderId\)/)
  assert.match(departure,/selectedProject=discard \? '' : snapshot\.environment\.projectId/)
})

test('profile alert activation checks availability before seeking consent to depart',()=>{
  const app=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8')
  const activation=app.slice(app.indexOf('async function openProfileReminder('),app.indexOf('async function updateWorkspace('))
  assert.match(activation,/const alerts=await readAlerts\(\)[\s\S]*?if\(!alerts\.some\(row=>row\.source==='profile' && row\.id===id\)\)\{[^\n]*return false\}[\s\S]*?if\(currentProject && !window\.confirm\([^\n]+\)\)return false\s+await showMenu\('reminders',!!currentProject\?\.initiated,id\)/)
})

test('Project rows restore by identity and folder moves exclude descendants',async()=>{
  const {projectColumn,projectDestinations}=await import('../src/project-column.ts')
  const {restore}=await import('../src/directories.ts')
  const folders=[
    {id:'outer',parentId:'',name:'Outer',revision:1},
    {id:'inner',parentId:'outer',name:'Inner',revision:1},
    {id:'other',parentId:'',name:'Other',revision:1}
  ]
  const project={id:'project',folderId:'inner',name:'First'}
  const list=projects=>projectColumn({folders,projects})
  const index=list([project])
  const cursor={id:project.id,parents:['outer','inner'],row:0}
  assert.deepEqual(index.path(project.id),[0,0,0])
  assert.deepEqual(restore(cursor,list([{...project,folderId:'other'}])),[1,0])
  assert.deepEqual(restore(cursor,list([])),[0,0,0])
  assert.deepEqual(projectDestinations(index.folderById,'outer'),[{id:'other',label:'Other'}])
  assert.ok(projectDestinations(index.folderById,'').some(folder=>folder.label==='Outer › Inner'))
})

test('Overlay Menu uses the confirmed return action and leaves Settings on its existing action',()=>{
  const source=readFileSync(new URL('../src/PersistentOverlay.svelte',import.meta.url),'utf8')
  assert.match(source,/onclick=\{\(\)=>activate\(openMenu\)\}>Menu</)
  assert.match(source,/onclick=\{\(\)=>activate\(onSettings\)\}>Settings</)
})

test('Overlay Menu confirms Project return, resumes on cancel and passes only explicit discard consent',async()=>{
  const {overlayMenuAction}=await import('../src/overlay-menu.ts')
  const regular='Return to the System Menu?'
  const unfinished='Discard this unfinished Project and return to the System Menu?'
  for(const [projectId,unfinishedProject,confirmed,expected] of [
    ['project',false,false,[regular,'resume']],
    ['project',false,true,[regular,[]]],
    ['project',true,false,[unfinished,'resume']],
    ['project',true,true,[unfinished,[true]]],
    ['',true,false,[[]]]
  ]){
    const calls=[]
    const request=overlayMenuAction(pending=>calls.push(pending))
    await request({projectId,unfinishedProject,confirm:message=>{calls.push(message);return confirmed},
      resume:()=>calls.push('resume'),onMenu:async (...args)=>calls.push(args)})
    assert.deepEqual(calls,[true,...expected,false])
  }
})

test('Overlay Menu ignores repeated activations until the guarded return settles',async()=>{
  const {overlayMenuAction}=await import('../src/overlay-menu.ts')
  const calls=[]
  const request=overlayMenuAction(pending=>calls.push(pending))
  const {promise,resolve}=Promise.withResolvers()
  const options={projectId:'project',
    confirm:()=>{calls.push('confirm');return true},
    resume:()=>assert.fail('unexpected resume'),
    onMenu:()=>{calls.push('menu');return promise}}
  const first=request(options)
  await request(options)
  assert.deepEqual(calls,[true,'confirm','menu'])
  resolve()
  await first
  await request(options)
  assert.deepEqual(calls,[true,'confirm','menu',false,true,'confirm','menu',false])
})

test('remapped keys retain one owner when switching between Project, Overlay and text input',async()=>{
  const {handleProjectBack}=await import('../src/project-keys.ts')
  const {canvasKey}=await import('../src/viewport.ts')
  const bindings={Escape:'b','/':'o',ArrowLeft:'h',Enter:'a'}
  let projectBack=0
  const back=()=>{projectBack++;return true}
  const press=(key,extra={})=>({key,defaultPrevented:false,preventDefault(){this.defaultPrevented=true},stopPropagation(){},...extra})
  const dispatch=(event,text,overlay)=>keyAction(event,text,overlay,false,boundKey(event.key,bindings))

  const entry=press('o')
  assert.equal(canvasKey(entry,bindings),undefined)
  assert.equal(handleProjectBack(entry,bindings,false,false,back),false)
  assert.equal(dispatch(entry,false,false),'toggle')

  const overlayBack=press('b')
  assert.equal(handleProjectBack(overlayBack,bindings,false,true,back),false)
  assert.equal(dispatch(overlayBack,false,true),'returnMenu')
  assert.equal(dispatch(press('b',{repeat:true}),false,true),'consume')
  assert.equal(dispatch(press('h'),false,true),'overlayMove')
  assert.equal(projectBack,0)

  for(const key of ['b','o','h','a']){
    const event=press(key)
    assert.equal(handleProjectBack(event,bindings,true,false,back),false)
    assert.equal(dispatch(event,true,false),undefined)
    assert.equal(event.defaultPrevented,false)
  }

  const projectEvent=press('b')
  assert.equal(handleProjectBack(projectEvent,bindings,false,false,back),true)
  assert.equal(projectEvent.defaultPrevented,true)
  assert.equal(dispatch(projectEvent,false,false),undefined)
  assert.equal(projectBack,1)
})

test('formula controls keep literal keys, clipboard chords and IME out of shared navigation',async t=>{
  const {handleProjectBack}=await import('../src/project-keys.ts')
  class Element {
    constructor(tagName,isContentEditable=false){Object.assign(this,{tagName,isContentEditable})}
  }
  class Input extends Element {
    constructor(){super('INPUT');this.type='text'}
  }
  for(const [name,value] of [['HTMLElement',Element],['HTMLInputElement',Input]]){
    const old=Object.getOwnPropertyDescriptor(globalThis,name)
    Object.defineProperty(globalThis,name,{configurable:true,value})
    t.after(()=>{if(old)Object.defineProperty(globalThis,name,old);else delete globalThis[name]})
  }
  const bindings={Escape:'b','/':'o',ArrowLeft:'h',Enter:'a'}
  const cancel=()=>assert.fail('Project Back executed while typing')
  for(const target of [new Input(),new Element('TEXTAREA'),new Element('DIV',true)]){
    const textEntry=isTextEntry(target)
    assert.equal(textEntry,true)
    for(const event of [
      {key:'b'}, {key:'o'}, {key:'h'}, {key:'a',repeat:true},
      {key:'v',ctrlKey:true}, {key:'c',metaKey:true},
      {key:'Escape',isComposing:true}, {key:'Enter',isComposing:true}
    ]){
      assert.equal(handleProjectBack(event,bindings,textEntry,false,cancel),false)
      assert.equal(keyAction(event,textEntry,false,false,boundKey(event.key,bindings)),undefined)
    }
  }
})

test('managed-file import preserves bytes and rejects an oversized file before reading',async()=>{
  const {encodeSourceFile,sourceFileLimit}=await import('../src/source-import.ts')
  const fixture=Uint8Array.from({length:sourceFileLimit},(_,index)=>index%256)
  const data=await encodeSourceFile({size:fixture.length,arrayBuffer:async()=>fixture.buffer})
  assert.deepEqual(Buffer.from(data,'base64'),Buffer.from(fixture))
  await assert.rejects(encodeSourceFile({size:sourceFileLimit+1,arrayBuffer:async()=>assert.fail('oversized file read')}),/1 MiB/)
})

test('managed media sends binary bytes through authenticated, cancellable requests',async t=>{
  const {mediaV1,RequestError}=await import('../src/api.ts')
  const previous=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  let token='media-session'
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=>token,removeItem:()=>{token=null}}})
  t.after(()=>{if(previous)Object.defineProperty(globalThis,'sessionStorage',previous);else delete globalThis.sessionStorage})
  const bytes=Uint8Array.of(0,127,255), file=new File([bytes],'x & y#%.png')
  const controller=new AbortController()
  t.mock.method(globalThis,'fetch',async (path,init)=>{
    const url=new URL(path,'http://test.invalid')
    assert.equal(url.origin,'http://test.invalid')
    assert.equal(init.headers.get('Authorization'),'Bearer media-session')
    assert.equal(init.credentials,'omit')
    assert.equal(init.redirect,'error')
    assert.equal(init.signal,controller.signal)
    if(init.signal.aborted)throw new DOMException('Transfer aborted','AbortError')
    if(url.pathname==='/api/media/import'){
      assert.equal(init.method,'POST')
      assert.equal(init.headers.get('Content-Type'),'application/octet-stream')
      assert.equal(init.body,file)
      assert.equal(url.searchParams.get('name'),file.name)
      assert.equal(url.searchParams.get('parentId'),'folder')
      assert.deepEqual(new Uint8Array(await init.body.arrayBuffer()),bytes)
      return Response.json({id:'image',kind:'file'})
    }
    assert.equal(init.method,'GET')
    assert.equal(init.body,undefined)
    if(url.pathname==='/api/media/file/foreign%2Fsource')return Response.json({error:'source_missing'},{status:404})
    if(url.pathname==='/api/media/file/image')return new Response(bytes)
    assert.fail('unexpected request '+url.pathname)
  })
  assert.equal((await mediaV1.importFile(file,'folder',controller.signal)).id,'image')
  assert.deepEqual(new Uint8Array(await (await mediaV1.download('image',controller.signal)).arrayBuffer()),bytes)
  await assert.rejects(mediaV1.download('foreign/source',controller.signal),error=>error instanceof RequestError && error.status===404)
  controller.abort()
  await assert.rejects(mediaV1.download('image',controller.signal),{name:'AbortError'})
})

test('backup capacity distinguishes available, near-limit and over-limit inventories',async()=>{
  const {backupCapacity,mediaFileLimit}=await import('../src/managed-media.ts')
  assert.equal(mediaFileLimit,16*1024*1024)
  assert.deepEqual(backupCapacity({used:50,limit:100}),{remaining:50,warning:''})
  assert.match(backupCapacity({used:90,limit:100}).warning,/approaching/)
  assert.deepEqual(backupCapacity({used:105,limit:100}),{remaining:0,warning:'This profile is at or above the backup limit.'})
})

test('media responses cannot complete into a different profile after their body is read',async t=>{
  const {mediaV1,RequestError}=await import('../src/api.ts')
  const previous=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  let token='before'
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=>token,removeItem:()=>{token=null}}})
  t.after(()=>{if(previous)Object.defineProperty(globalThis,'sessionStorage',previous);else delete globalThis.sessionStorage})
  t.mock.method(globalThis,'fetch',async ()=>({
    ok:true,headers:new Headers({'X-Image-Width':'10','X-Image-Height':'10'}),
    async json(){token='after';return {id:'file',used:1,limit:2}},
    async blob(){token='after';return new Blob(['old profile data'])}
  }))
  for(const request of [()=>mediaV1.importFile(new File(['test'],'file.bin')),()=>mediaV1.download('file'),
    ()=>mediaV1.preview('file'),()=>mediaV1.capacity()]){
    token='before'
    await assert.rejects(request(),error=>error instanceof RequestError && error.status===401)
    assert.equal(token,'after')
  }
})

test('Data Management participates in Overlay transfer and blocks global keyboard dispatch while open',()=>{
  const source=readFileSync(new URL('../src/PersistentOverlay.svelte',import.meta.url),'utf8')
  assert.match(source,/onclick=\{\(\)=>activate\(\(\)=>\{surface='sources'\}\)\}>Data Management</)
  assert.match(source,/<SourceManager \{busy\} \{expired\} backBinding=\{keys\.Escape\} finish=\{finishSurface\}/)
  const manager=readFileSync(new URL('../src/SourceManager.svelte',import.meta.url),'utf8')
  assert.match(manager,/await changeSource\(command\)[\s\S]*window\.dispatchEvent\(new Event\('portfolio-sources-changed'\)\)/)
  assert.match(manager,/mediaV1\.importFile\(selected,destination,controller\.signal\)[\s\S]*window\.dispatchEvent\(new Event\('portfolio-sources-changed'\)\)/)
  assert.match(manager,/function keyboard\(event:KeyboardEvent\)\{\s*event\.stopPropagation\(\)/)
})

test('recovery commands retain the reviewed ticket and require exact consent only for replacement and rollback',async()=>{
  const {backupName,recoveryCommand,recoveryError,recoveryOutcomes}=await import('../src/recovery-ui.ts')
  const {RequestError}=await import('../src/api.ts')
  const profile={ticket:'verified-ticket',installed:true,name:'Research profile'}
  for(const type of ['restore','rollback']){
    assert.equal(recoveryCommand({type,profile},''),undefined)
    assert.equal(recoveryCommand({type,profile},'research profile'),undefined)
    assert.equal(recoveryCommand({type,profile},'Research profile '),undefined)
    assert.deepEqual(recoveryCommand({type,profile},profile.name),{type,ticket:profile.ticket,confirmation:profile.name})
  }
  assert.deepEqual(recoveryCommand({type:'restore',profile:{...profile,installed:false}},''),
    {type:'restore',ticket:profile.ticket,confirmation:''})
  assert.equal(backupName(new Date('2026-12-05T10:20:30.123Z')),'portfolio-backup-2026-12-05T10-20-30-123Z.zip')
  assert.match(recoveryError(new RequestError(401,'session_required'),'restore'),/Relaunch/)
  assert.match(recoveryError(new RequestError(409,'stale_ticket'),'restore'),/Review/)
  assert.match(recoveryError(new RequestError(413,'too_large'),'restore'),/size/)
  assert.match(recoveryError(new RequestError(507,'disk_full'),'restore'),/insufficient storage/)
  assert.match(recoveryOutcomes.restored,/applied/)
  assert.match(recoveryOutcomes.resumed,/interrupted recovery at startup/)
  assert.match(recoveryOutcomes.reverted,/previous profile/)
})

test('streamed backup writes exact bytes and aborts a truncated transfer before publishing',async()=>{
  const {writeBackupStream}=await import('../src/recovery-ui.ts')
  const archive=()=>new ReadableStream({start(controller){
    controller.enqueue(Uint8Array.of(0,127))
    controller.enqueue(Uint8Array.of(255))
    controller.close()
  }})
  const bytes=[],progress=[]
  let finished=false,aborted=false
  const destination=()=>new WritableStream({
    write(chunk){bytes.push(...chunk)},close(){finished=true},abort(){aborted=true}
  })
  await writeBackupStream(archive(),destination(),n=>progress.push(n))
  assert.deepEqual(bytes,[0,127,255])
  assert.deepEqual(progress,[2,3])
  assert.equal(finished,true)
  finished=false
  let firstChunkWritten
  const partialWrite=new Promise(resolve=>{firstChunkWritten=resolve})
  const truncated=new ReadableStream({
    start(controller){controller.enqueue(Uint8Array.of(42))},
    async pull(controller){await partialWrite;controller.error(Error('Backup transfer ended early'))}
  })
  const incomplete=new WritableStream({
    write(chunk){bytes.push(...chunk);firstChunkWritten()},close(){finished=true},abort(){aborted=true}
  })
  await assert.rejects(writeBackupStream(truncated,incomplete,()=>{}),/ended early/)
  assert.equal(bytes.at(-1),42)
  assert.equal(aborted,true)
  assert.equal(finished,false)
})

test('managed download retains exact bytes and sanitizes path-like display names',async()=>{
  const {decodeSourceFile,sourceDownloadName,sourceFileLimit}=await import('../src/source-import.ts')
  const data=Uint8Array.of(0,127,128,255)
  const file=decodeSourceFile(Buffer.from(data).toString('base64'))
  assert.equal(file.type,'application/octet-stream')
  assert.deepEqual(new Uint8Array(await file.arrayBuffer()),data)
  assert.equal(decodeSourceFile('').size,0)
  assert.equal(sourceDownloadName('../folder\\file.txt'),'.._folder_file.txt')
  assert.equal(sourceDownloadName('..'),'download')
  assert.throws(()=>decodeSourceFile(Buffer.alloc(sourceFileLimit+1).toString('base64')),/1 MiB/)
})

test('shared source adapter submits typed identities and reads managed bytes through the active session',async t=>{
  const {readSources,changeSource,readManagedFile}=await import('../src/api.ts')
  const old=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=> 'synthetic'}})
  t.after(()=>{if(old)Object.defineProperty(globalThis,'sessionStorage',old);else delete globalThis.sessionStorage})
  const calls=[]
  t.mock.method(globalThis,'fetch',async (path,init)=>{
    assert.equal(init.headers.get('Authorization'),'Bearer synthetic')
    calls.push([path,init.method,init.body && JSON.parse(init.body)])
    return Response.json(path.endsWith('/file')?{name:'report.txt',data:'AA=='}:[])
  })
  const schema={action:'schema',parentId:'domain-id',name:'Units',valueType:'integer'}
  const attribute={action:'attribute',parentId:'entity-id',name:'Units',value:'9007199254740993',schemaId:'schema-id'}
  await readSources()
  await changeSource(schema)
  await changeSource(attribute)
  const folder={action:'folder',name:'Nested',parentId:'parent-folder'}
  const imported={action:'import',name:'report.txt',parentId:'folder-id',data:'AA=='}
  const move={action:'move',id:'file-id',revision:4,parentId:''}
  for(const command of [folder,imported,move])await changeSource(command)
  assert.deepEqual(await readManagedFile('file-id'),{name:'report.txt',data:'AA=='})
  assert.deepEqual(calls,[
    ['/api/sources','GET',undefined],
    ['/api/sources','POST',schema],
    ['/api/sources','POST',attribute],
    ['/api/sources','POST',folder],
    ['/api/sources','POST',imported],
    ['/api/sources','POST',move],
    ['/api/sources/file','POST',{id:'file-id'}]
  ])
})

test('source errors distinguish protected references, stale records and missing managed bytes',async()=>{
  const {RequestError}=await import('../src/api.ts')
  const {sourceFailure}=await import('../src/source-errors.ts')
  const used=sourceFailure(new RequestError(409,'source_in_use'))
  assert.match(used.message,/in use/)
  assert.equal(used.reload,false)
  const stale=sourceFailure(new RequestError(409,'stale_revision'))
  assert.match(stale.message,/Review its current details/)
  assert.equal(stale.reload,true)
  assert.equal(sourceFailure(new RequestError(404,'source_missing')).reload,true)
  const bytes=sourceFailure(new RequestError(503,'source_unavailable'))
  assert.match(bytes.message,/bytes are unavailable/)
  assert.equal(bytes.reload,false)
  assert.equal(sourceFailure(new RequestError(401,'session_required')).expired,true)
})

test('Data Management Back respects text, composition, native keys and repeats',async()=>{
  const {sourceDialogKey}=await import('../src/navigation.ts')
  const press=(key,{text=false,button=false,...flags}={})=>sourceDialogKey({key,...flags},text,button,'b')
  assert.equal(press('b',{button:true}),'close')
  assert.equal(press('b',{text:true}),undefined)
  assert.equal(press('Escape',{text:true}),'close')
  assert.equal(press('b',{repeat:true}),'consume')
  assert.equal(press('Escape',{text:true,repeat:true}),'consume')
  assert.equal(press('Escape',{text:true,isComposing:true}),undefined)
  assert.equal(press('b',{ctrlKey:true}),undefined)
  assert.equal(press('b',{shiftKey:true}),undefined)
  assert.equal(press('b',{defaultPrevented:true}),undefined)
  assert.equal(press('Enter',{button:true}),undefined)
  assert.equal(press('Enter',{button:true,repeat:true}),'consume')
  assert.equal(press('Enter',{text:true,repeat:true}),undefined)
  assert.equal(press('Tab'),undefined)
  assert.equal(press('Tab',{shiftKey:true}),undefined)
})

test('managed folders retain nested paths and allow only current, acyclic moves by ID',async()=>{
  const {managedFolders}=await import('../src/managed-folders.ts')
  const root={id:'root-folder',kind:'folder',name:'Research',revision:1}
  const child={id:'child',kind:'folder',name:'References',parentId:root.id,revision:2}
  const other={id:'other',kind:'folder',name:'Archive',revision:1}
  const file={id:'file',kind:'file',name:'sample.txt',parentId:child.id,revision:4}
  const index=managedFolders([root,child,other,file])
  assert.equal(index.pathLabel(child.id),'Managed files › Research › References')
  assert.deepEqual(index.destinations(root.id),[{id:other.id,label:'Managed files › Archive'}])
  assert.equal(index.nonempty(child.id),true)
  assert.equal(index.nonempty(other.id),false)
  assert.equal(index.move(root,child.id),undefined)
  assert.equal(index.move(child,child.id),undefined)
  assert.equal(index.move({...file,revision:3},other.id),undefined)
  assert.equal(index.move(file,'missing'),undefined)
  assert.equal(index.move(file,child.id),undefined)
  assert.deepEqual(index.move(file,other.id),{action:'move',id:file.id,revision:4,parentId:other.id})
  assert.deepEqual(index.move(child,''),{action:'move',id:child.id,revision:2,parentId:''})
  const moved=managedFolders([root,{...child,parentId:other.id,revision:3},other,file])
  assert.equal(moved.pathLabel(file.parentId),'Managed files › Archive › References')
  assert.deepEqual(moved.move(file,''),{action:'move',id:file.id,revision:4,parentId:''})
})

test('Skills Milestone projections replace display labels while retaining native identity',async()=>{
  const {skillReturnContext,withMilestoneLabels}=await import('../src/skill-milestones.ts')
  const entry={id:'reference',parent:'folder',kind:'milestone',body:'element',label:''}
  const tree={revision:4,entries:[entry]}
  for(const [rows,label] of [[null,'Milestone'],[[],'Missing Milestone'],[[{elementId:'element',title:'Renamed'}],'Renamed']]){
    const projected=withMilestoneLabels(tree,rows)
    assert.deepEqual(projected,{revision:4,entries:[{...entry,label}]})
  }
  assert.equal(entry.label,'')
  const context=skillReturnContext()
  const cursor={id:'reference',parents:['folder'],row:1}
  context.remember('profile',cursor)
  assert.equal(context.take('other-profile'),undefined)
  assert.equal(context.take('profile'),undefined)
  context.remember('profile',cursor)
  assert.equal(context.take('profile'),cursor)
  assert.equal(context.take('profile'),undefined)
})

test('Overlay profile alerts route by reminder ID through their own shell callback',()=>{
  const overlay=readFileSync(new URL('../src/PersistentOverlay.svelte',import.meta.url),'utf8')
  assert.match(overlay,/if\(alert.source==='profile'\)await onProfileReminder\?\.\(alert.id\)/)
  assert.match(overlay,/else if\(alert.target\)await onWorkTarget\?\.\(alert.target\)/)
  const app=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8')
  assert.match(app,/onProfileReminder={openProfileReminder}/)
  assert.match(app,/menuRequest={target:'reminders',entryId:id}/)
})

test('Overlay acknowledges the exact alert occurrence without changing source navigation or browser preferences',()=>{
  const overlay=readFileSync(new URL('../src/PersistentOverlay.svelte',import.meta.url),'utf8')
  assert.match(overlay,/visibleDeviceAlerts\(alerts \?\? \[\],deviceAlerts\)/)
  assert.match(overlay,/unacknowledged=\$derived\(alerts\?\.filter\(alert=>!alert.acknowledged\)\.length\)/)
  const acknowledgment=overlay.split('async function acknowledge(')[1].split('function enterOverlay(')[0]
  assert.match(acknowledgment,/alertVersion\+\+[\s\S]*?await acknowledgeAlert\(id,occurrence\)/)
  assert.match(acknowledgment,/row.id===id && row.occurrence===occurrence \? \{\.\.\.row,acknowledged:true\}/)
  assert.doesNotMatch(acknowledgment,/onProfileReminder|onWorkTarget|writeDeviceAlerts|completeReminder|timerAction/)
  assert.match(overlay,/mounted && !recoveryEnding && version===alertVersion\)\{\s*alerts=rows/)
})

test('only Skills Milestone entries can resolve a Project activation target',async()=>{
  const {milestoneForEntry}=await import('../src/skill-milestones.ts')
  const projection={elementId:'same-id',focusId:'focus',workspaceId:'workspace',projectId:'project'}
  const base={id:'entry',parent:'',label:'',body:'same-id'}
  assert.equal(milestoneForEntry({...base,kind:'text'},[projection]),undefined)
  assert.equal(milestoneForEntry({...base,kind:'url'},[projection]),undefined)
  assert.equal(milestoneForEntry({...base,kind:'milestone'},null),undefined)
  assert.equal(milestoneForEntry({...base,kind:'milestone'},[projection]),projection)
})

test('profile reminder scheduling preserves date-only intent and unchanged timed epochs',async()=>{
  const {reminderSchedule,reminderScheduleFields}=await import('../src/reminders.ts')
  const date='2027-02-03'
  assert.deepEqual(reminderSchedule(date,''),{due:null,dateOnly:date})
  assert.deepEqual(reminderScheduleFields({dateOnly:date,due:42}),{date,clock:''})
  assert.deepEqual(reminderSchedule('',''),{due:null})
  const timed=new Date(date+'T14:35:29').getTime()/1000
  const existing={due:timed}
  assert.deepEqual(reminderScheduleFields(existing),{date,clock:'14:35'})
  assert.deepEqual(reminderSchedule(date,'14:35',existing),existing)
  assert.deepEqual(reminderSchedule(date,'',existing),{due:null,dateOnly:date})
  assert.deepEqual(reminderSchedule(date,'14:36',existing),{due:new Date(date+'T14:36').getTime()/1000})
})

test('Management adapters carry identities, preconditions and local session scope', async t => {
  const {
    searchSources, changeSourceRelationship, copyManagedFile, inspectLinks,
    changeLink, changeTimer, RequestError,
  } = await import('../src/api.ts')
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'sessionStorage')
  let token = 'first-profile'
  Object.defineProperty(globalThis, 'sessionStorage', {configurable: true, value: {
    getItem: () => token,
    removeItem: () => { token = null },
  }})
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, 'sessionStorage', previous)
    else delete globalThis.sessionStorage
  })

  const requests = []
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    requests.push({path, method: init.method, authorization: init.headers.get('Authorization'), body: JSON.parse(init.body)})
    assert.equal(init.credentials, 'omit')
    assert.equal(init.redirect, 'error')
    return new Response(JSON.stringify({items: [], more: false}))
  })

  await searchSources({kind: 'managed', text: 'manual', offset: 32, limit: 32})
  await changeSourceRelationship({action: 'update', id: 'edge', revision: 4, sourceRevision: 8, targetRevision: 2, name: 'uses'})
  await copyManagedFile('file', 3, 'folder', 'copy.png')
  await inspectLinks('file', 0, 32)
  await changeLink({action: 'delete', id: 'link', revision: 6})
  await changeTimer({action: 'pause', revision: 2})
  assert.deepEqual(requests.map(({path, body}) => [path, body]), [
    ['/api/sources/search', {kind: 'managed', text: 'manual', offset: 32, limit: 32}],
    ['/api/sources/relationships', {action: 'update', id: 'edge', revision: 4, sourceRevision: 8, targetRevision: 2, name: 'uses'}],
    ['/api/sources/copy', {id: 'file', revision: 3, parentId: 'folder', name: 'copy.png'}],
    ['/api/sources/links', {action: 'inspect', targetId: 'file', offset: 0, limit: 32}],
    ['/api/sources/links', {action: 'delete', id: 'link', revision: 6}],
    ['/api/timer', {action: 'pause', revision: 2}],
  ])
  assert.ok(requests.every(({method, authorization}) => method === 'POST' && authorization === 'Bearer first-profile'))

  globalThis.fetch.mock.mockImplementation(async () => {
    token = 'next-profile'
    return new Response(JSON.stringify({items: [{id: 'old-source'}]}))
  })
  await assert.rejects(searchSources({kind: 'entity', offset: 0, limit: 32}), err => err instanceof RequestError && err.status === 401)
  assert.equal(token, 'next-profile')
})

test('managed references open only their exact whole-Element Project location', async t => {
  const {managedWorkTarget} = await import('../src/managed-location.ts')
  const {navigateWork} = await import('../src/api.ts')
  const {ProjectDepartureGate} = await import('../src/shell.ts')
  const link = {
    id: 'reference', revision: 2, context: 'project', ownerId: 'element',
    targetId: 'file', targetKind: 'file', label: 'Image', missing: false,
    projectId: 'project', workspaceId: 'workspace', focusId: 'focus',
  }
  const target = managedWorkTarget('file', link)
  assert.deepEqual(target, {
    projectId: 'project', workspaceId: 'workspace', focusId: 'focus', elementId: 'element', itemId: '',
  })
  for (const invalid of [
    {...link, missing: true}, {...link, context: 'overlay'}, {...link, targetKind: 'folder'},
    {...link, targetId: 'other'}, {...link, workspaceId: ''}, {...link, ownerId: ''},
  ]) assert.equal(managedWorkTarget('file', invalid), undefined)

  const previous = Object.getOwnPropertyDescriptor(globalThis, 'sessionStorage')
  Object.defineProperty(globalThis, 'sessionStorage', {configurable: true, value: {getItem: () => 'local-session'}})
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, 'sessionStorage', previous)
    else delete globalThis.sessionStorage
  })
  const origin = {projectId: 'previous-project', revision: 8}
  const requests = []
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, '/api/work-target')
    assert.equal(init.headers.get('Authorization'), 'Bearer local-session')
    requests.push(JSON.parse(init.body))
    return new Response(JSON.stringify({projectId: 'project', revision: 9}))
  })
  const gate = new ProjectDepartureGate()
  const open = () => navigateWork(origin, 3, target, true, false, 'file')
  await gate.run(async () => false, () => true, open)
  await gate.run(async () => true, () => false, open)
  assert.deepEqual(requests, [])
  await gate.run(async () => true, () => true, open)
  assert.deepEqual(requests, [{origin, workspaceRevision: 3, target, confirmed: true, discard: false, sourceId: 'file'}])

  await navigateWork(origin, 3, {...target, itemId: 'reminder-item'}, true, false)
  assert.equal(requests[1].target.itemId, 'reminder-item')
  assert.equal('sourceId' in requests[1], false)

  const app = readFileSync(new URL('../src/App.svelte', import.meta.url), 'utf8')
  const manager = readFileSync(new URL('../src/SourceManager.svelte', import.meta.url), 'utf8')
  assert.match(app, /onManagedLocation=\{\(sourceId,target\)=>openWorkTarget\(target,false,sourceId\)\}/)
  assert.match(app, /await guardDeparture\('workspace',[\s\S]*?await projectView\?\.flushViewport\(\)\s*if\(!sameOrigin\(\)\)return\s*const next=await navigateWork\([^\n]*sourceId\)/)
  assert.match(manager, /dialog\.close\(\)[\s\S]*?opened=await onManagedLocation\(sourceId,target\)/)
  assert.match(manager, /if\(opened\)finish\(false\)[\s\S]*?dialog\.showModal\(\)\s*if\(control\.isConnected && !control\.disabled\)control\.focus\(\)/)
})

test('Primary Instance opens the native shell and recovery without accessing private assent receipts', () => {
  const app = readFileSync(new URL('../src/App.svelte', import.meta.url), 'utf8')
  const api = readFileSync(new URL('../src/api.ts', import.meta.url), 'utf8')
  const menu = readFileSync(new URL('../src/SystemMenu.svelte', import.meta.url), 'utf8')
  const blocks = parse(app, {modern: true}).fragment.nodes.filter(node => node.type === 'IfBlock')
  const environment = blocks.find(node => app.slice(node.start, node.end).startsWith('{#if profile && settings && trees && catalog}'))
  assert.ok(environment)
  const shell = app.slice(environment.start, environment.end)
  assert.match(shell, /<ProjectEnvironment/)
  assert.match(shell, /<SystemMenu/)
  assert.match(shell, /<Overlay canRestore=\{\(\)=>!currentProject && !busy && hasSession\(\) && menuView\?\.canRestore\(\)===true\}/)
  assert.match(app, /await unlock\(value\)\s*await load\(\)/)
  const load=app.slice(app.indexOf('async function load('),app.indexOf('async function refreshNotes('))
  assert.match(load,/const start=await readClientContext\(\)[\s\S]*?await Promise\.all\(\[readProfile\(\), readSettings\(\),[\s\S]*?const context=await readClientContext\(\)[\s\S]*?if\(!active\(\)\)return false/)
  assert.match(load,/context\.profileId!==current\.id \|\| context\.contextId!==start\.contextId \|\| context\.generation!==start\.generation \|\| context\.profileId!==start\.profileId/)
  assert.match(load,/throw new RequestError\(409,'profile_changed'\)[\s\S]*?catalog=projects/)
  assert.doesNotMatch(app + api, /\/api\/agreement|\/api\/recovery\/prepare|agreement_required|AgreementDocument/)
  const recovery=readFileSync(new URL('../src/RecoveryPanel.svelte',import.meta.url),'utf8')
  assert.match(recovery,/\{#if primary\}[\s\S]*?Current owner password[\s\S]*?autocomplete="current-password"/)
  assert.match(recovery,/const ownerPassword=primary\?password:undefined\s*password=''[\s\S]*?await rollbackBackup\(command\.ticket,command\.confirmation,ownerPassword\)/)
  assert.match(recovery,/if\(primary\)\{[\s\S]*?dispatchEvent\(new Event\('portfolio-primary-recovered'\)\)[\s\S]*?\}else await requireRelaunch/)
  assert.match(app,/message='Recovery completed\. Choose a saved workspace or start fresh before editing\.'/)
  assert.match(menu,/\{#if !primary\}<button[^>]*onclick=\{\(\)=>pendingExit='shutdown'\}/)
  const settings = root(1)
  const application = categories[settings.category].entries.findIndex(entry => entry.label === 'Application information')
  assert.equal(view(choose(settings, application)).selected.label, 'Application information')
  assert.match(menu, /option==='Application information'\}\s*<ApplicationInformation\/>/)
})

test('Quick Note drafts stay bounded and recover only in their authenticated tab and profile', async () => {
  const {isQuickNoteContext, quickNoteDraftKey, readQuickNoteDraft, removeQuickNoteDraft, reviewQuickNoteDraft, writeQuickNoteDraft} =
    await import('../src/quick-note-draft.ts')
  const values = new Map([['portfolio.session', 'session-token']])
  const storage = {
    getItem: key => values.get(key) ?? null,
    setItem: (key, value) => values.set(key, value),
    removeItem: key => values.delete(key),
  }
  const owner = {contextId: 'server-context', profileId: 'profile-a', generation: 'generation-1'}
  const draft = {
    ...owner, version: 1, kind: 'quick-note', destination: 'directory-id', baseRevision: 12,
    body: '<input> / 日本語', uncertain: true,
  }
  assert.equal(isQuickNoteContext({...owner, generation: 3}), false)
  assert.equal(isQuickNoteContext(owner), true)
  writeQuickNoteDraft(storage, {...draft, token: 'session-token'})
  assert.equal(values.size, 2)
  assert.doesNotMatch(values.get(quickNoteDraftKey), /session-token/)
  assert.deepEqual(readQuickNoteDraft(storage, owner), draft)
  assert.equal(readQuickNoteDraft(storage, {...owner, contextId: 'other-tab'}), undefined)
  assert.equal(readQuickNoteDraft(storage, {...owner, profileId: 'profile-b'}), undefined)
  assert.equal(reviewQuickNoteDraft(draft, {...owner, contextId: 'other-tab'}, 12, true), 'unavailable')
  assert.equal(reviewQuickNoteDraft(draft, owner, 12, true), 'ready')
  assert.equal(reviewQuickNoteDraft(draft, owner, 13, true), 'review')
  assert.equal(reviewQuickNoteDraft(draft, owner, 12, false), 'review')
  const replacement = {...owner, generation: 'generation-2'}
  assert.equal(reviewQuickNoteDraft(readQuickNoteDraft(storage, replacement), replacement, 12, true), 'review')

  assert.throws(() => writeQuickNoteDraft(storage, {...draft, body: 'x'.repeat(8193)}), /limit/)
  assert.throws(() => writeQuickNoteDraft({...storage, setItem: () => { throw new Error('quota') }}, {...draft, body: 'draft two'}), /quota/)
  assert.deepEqual(readQuickNoteDraft(storage, owner), draft)
  const reconciled = {...draft, ...replacement, body: 'Reviewed text'}
  writeQuickNoteDraft(storage, reconciled)
  removeQuickNoteDraft(storage, draft)
  assert.deepEqual(readQuickNoteDraft(storage, replacement), reconciled)
  removeQuickNoteDraft(storage, reconciled)
  assert.equal(readQuickNoteDraft(storage, replacement), undefined)
  assert.equal(values.get('portfolio.session'), 'session-token')
})

test('Quick Note confirms a committed save before a refresh can expire the session', async () => {
  const {commitQuickNote} = await import('../src/quick-note.ts')
  const {RequestError} = await import('../src/api.ts')
  const events = []
  const result = await commitQuickNote(
    async () => { events.push('commit') },
    async () => { events.push('refresh'); throw new RequestError(401, 'session_required') },
    () => events.push('expired'),
    () => events.push('clear matching draft'),
  )
  assert.equal(result, 'refresh-needed')
  assert.deepEqual(events, ['commit', 'clear matching draft', 'refresh', 'expired'])
  assert.equal(await commitQuickNote(async () => { throw new Error('reply lost') }, async () => {}, () => {},
    () => assert.fail('unconfirmed save must retain its draft')), 'failed')
})

test('device alert preferences filter presentation without touching authoritative alert data', async () => {
  const {defaultDeviceAlerts, deviceAlertKey, readDeviceAlerts, visibleDeviceAlerts, writeDeviceAlerts} =
    await import('../src/device-alert-preferences.ts')
  const saved = new Map()
  const storage = {getItem: key => saved.get(key) ?? null, setItem: (key, value) => saved.set(key, value)}
  const secondDevice = {getItem: () => null, setItem: () => assert.fail('other browser storage untouched')}
  assert.deepEqual(readDeviceAlerts(storage), defaultDeviceAlerts)
  saved.set(deviceAlertKey, JSON.stringify({version:1,reminders:true,projects:true,countdown:true}))
  assert.deepEqual(readDeviceAlerts(storage), defaultDeviceAlerts)
  writeDeviceAlerts(storage, {reminders: false, projects: true, countdown: false, sound:true})
  assert.deepEqual(readDeviceAlerts(secondDevice), defaultDeviceAlerts)
  assert.equal(readDeviceAlerts(storage).sound,true)
  assert.equal(saved.size, 1)
  assert.match(saved.get(deviceAlertKey), /"version":1/)
  const alerts = [{id: 'profile', source: 'profile'}, {id: 'm', source: 'milestone'},
    {id: 'l', source: 'list'}, {id: 'timer', source: 'timer'}]
  assert.deepEqual(visibleDeviceAlerts(alerts, readDeviceAlerts(storage)).map(alert => alert.id), ['m', 'l'])
  assert.equal(alerts.length, 4)
  saved.set(deviceAlertKey, '{"version":1,"reminders":0}')
  assert.throws(() => readDeviceAlerts(storage), /Invalid/)
})

test('foreground alert sound ignores backlogs, repeats, disabled categories and acknowledged occurrences',async()=>{
  const {alertSoundTracker}=await import('../src/alert-sound.ts')
  const {defaultDeviceAlerts}=await import('../src/device-alert-preferences.ts')
  const seen=new Set()
  const tracker=alertSoundTracker(seen)
  const sound={...defaultDeviceAlerts,sound:true,countdown:false}
  const alert=(id,occurrence='first')=>({id,occurrence,source:'profile'})
  const existing=alert('existing')
  const fresh=alert('fresh')
  assert.equal(tracker.observe([existing],sound,true),false)
  assert.equal(tracker.observe([existing,fresh],sound,true),true)
  assert.equal(tracker.observe([],sound,true),false)
  assert.equal(tracker.observe([fresh],sound,true),false)
  assert.equal(tracker.observe([alert('fresh','recurrence')],sound,true),true)
  assert.equal(tracker.observe([{...alert('ack'),acknowledged:true},{...alert('timer'),source:'timer'},alert('old-format','')],sound,true),false)
  assert.equal(tracker.observe([alert('ack'),alert('timer', 'different')],defaultDeviceAlerts,true),false)
  assert.equal(tracker.observe([alert('background')],sound,false),false)
  assert.equal(tracker.observe([alert('background'),alert('return backlog')],sound,true),false)
  tracker.reset()
  assert.equal(tracker.observe([alert('reconnect backlog')],sound,true),false)
  assert.equal(tracker.observe([alert('post-reconnect')],sound,true),true)
  const remounted=alertSoundTracker(seen)
  assert.equal(remounted.observe([],sound,true),false)
  assert.equal(remounted.observe([fresh],sound,true),false)
})

test('alert audio stays silent before explicit unlock and while the browser suspends it',async t=>{
  const {alertAudioRunning,playAlertAudio,stopAlertAudio,unlockAlertAudio}=await import('../src/alert-sound.ts?audio-policy')
  const previous=Object.getOwnPropertyDescriptor(globalThis,'AudioContext')
  const calls=[]
  let context
  class MockAudio {
    state='suspended'
    currentTime=1
    destination={}
    constructor(){context=this;calls.push('create context')}
    async resume(){calls.push('resume');this.state='running'}
    createGain(){return {gain:{setValueAtTime(){},linearRampToValueAtTime(){}},connect(){},disconnect(){}}}
    createOscillator(){
      return {frequency:{},connect:gain=>gain,disconnect(){},start:()=>calls.push('start'),stop:()=>calls.push('stop')}
    }
  }
  Object.defineProperty(globalThis,'AudioContext',{configurable:true,value:MockAudio})
  t.after(()=>{if(previous)Object.defineProperty(globalThis,'AudioContext',previous);else delete globalThis.AudioContext})
  playAlertAudio()
  assert.deepEqual(calls,[])
  assert.equal(await unlockAlertAudio(),true)
  assert.equal(alertAudioRunning(),true)
  playAlertAudio()
  playAlertAudio()
  stopAlertAudio()
  context.state='suspended'
  playAlertAudio()
  assert.deepEqual(calls,['create context','resume','start','stop','stop'])
  assert.equal(alertAudioRunning(),false)
})

test('Quick Note context identity comes from an authenticated, session-bound Core read', async t => {
  const {readClientContext, RequestError} = await import('../src/api.ts')
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'sessionStorage')
  let token = 'session-a'
  Object.defineProperty(globalThis, 'sessionStorage', {configurable: true, value: {getItem: () => token}})
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, 'sessionStorage', previous)
    else delete globalThis.sessionStorage
  })
  const context = {contextId: 'context-id', profileId: 'profile-id', generation: 'incarnation'}
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, '/api/client-context')
    assert.equal(init.method, 'GET')
    assert.equal(init.headers.get('Authorization'), 'Bearer session-a')
    assert.equal(init.body, undefined)
    return new Response(JSON.stringify(context))
  })
  assert.deepEqual(await readClientContext(), context)
  globalThis.fetch.mock.mockImplementation(async () => {
    token = 'session-b'
    return new Response(JSON.stringify(context))
  })
  await assert.rejects(readClientContext(), err => err instanceof RequestError && err.status === 401)
})

test('native backup handoff requests one ticket through the authenticated API', async t => {
  const {requestBackupDownload} = await import('../src/recovery-api.ts')
  const {RequestError} = await import('../src/api.ts')
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'sessionStorage')
  let token = 'first-session'
  Object.defineProperty(globalThis, 'sessionStorage', {configurable:true, value:{getItem:()=>token}})
  t.after(()=>{
    if(previous)Object.defineProperty(globalThis,'sessionStorage',previous)
    else delete globalThis.sessionStorage
  })
  const requests=[]
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    requests.push(path)
    assert.equal(init.method,'POST')
    assert.equal(init.headers.get('Authorization'),'Bearer first-session')
    assert.equal(init.headers.get('Content-Type'),null)
    assert.equal(init.body,undefined)
    assert.equal(init.redirect,'error')
    return new Response(JSON.stringify({ticket:'opaque+/='}))
  })
  assert.equal(await requestBackupDownload(),'opaque+/=')
  assert.deepEqual(requests,['/api/recovery/download-ticket'])
  globalThis.fetch.mock.mockImplementation(async()=>{
    token='replacement-session'
    return new Response(JSON.stringify({ticket:'old-ticket'}))
  })
  await assert.rejects(requestBackupDownload(),error=>error instanceof RequestError && error.status===401)
  assert.equal(token,'replacement-session')
  globalThis.fetch.mock.mockImplementation(async()=>new Response(JSON.stringify({ticket:''})))
  await assert.rejects(requestBackupDownload(),/Invalid backup download ticket/)
})

test('backup ticket is posted as the only form field in the dedicated download window', async () => {
  const {submitBackupDownload}=await import('../src/recovery-api.ts')
  let sent
  let removed=false
  const elements={}
  const target={
    closed:false,location:{href:'about:blank'},
    document:{
      head:{append:node=>assert.equal(node.name,'referrer')},
      body:{append:node=>assert.equal(node,elements.form)},
      createElement(tag){
        const node=elements[tag]={}
        if(tag==='form'){
          node.append=input=>{node.input=input}
          node.submit=()=>{
            sent={action:node.action,method:node.method,target:node.target,enctype:node.enctype,
              name:node.input.name,type:node.input.type,value:node.input.value}
          }
          node.remove=()=>{removed=true}
        }
        return node
      },
    },
  }
  assert.equal(submitBackupDownload(target,'https://portfolio.local','signed+/='),true)
  assert.deepEqual(sent,{
    action:'https://portfolio.local/api/recovery/download',method:'POST',target:'_self',
    enctype:'application/x-www-form-urlencoded',name:'ticket',type:'hidden',value:'signed+/=',
  })
  assert.equal(elements.meta.content,'same-origin')
  assert.equal(elements.input.value,'')
  assert.equal(removed,true)
  assert.equal(submitBackupDownload({...target,closed:true},'https://portfolio.local','unused'),false)
  assert.equal(submitBackupDownload({...target,location:{href:'https://other.local/'}},'https://portfolio.local','unused'),false)

  const panel=readFileSync(new URL('../src/RecoveryPanel.svelte',import.meta.url),'utf8')
  assert.match(panel,/window\.open\('','_blank'\)[\s\S]*?target\.opener=null[\s\S]*?await requestBackupDownload\(\)/)
  assert.match(panel,/Download requested\. Check browser Downloads for completion/)
  assert.doesNotMatch(panel,/exportBackup|\.blob\(|createObjectURL/)
  assert.match(panel,/await writeBackupStream\(body,output/)
})

test('native editor drafts store changed input and isolate targets, profiles, and generations', async () => {
  const {changedDraftFields,listNativeDrafts,readNativeDraft,removeNativeDraft,reviewNativeDraft,writeNativeDraft} =
    await import('../src/native-drafts.ts')
  const values=new Map([['portfolio.session','credential']])
  const storage={
    getItem:key=>values.get(key) ?? null,
    setItem:(key,value)=>values.set(key,value),
    removeItem:key=>values.delete(key),
  }
  const owner={contextId:'tab',profileId:'profile',generation:'g1'}
  const fields=changedDraftFields({name:'Edited',key:'original-key',aliases:['Changed alias']},
    {name:'Original',key:'original-key',aliases:['Original alias']})
  assert.deepEqual(fields,{name:'Edited',aliases:['Changed alias']})
  const original={...owner,kind:'source-update',target:'entity',revision:4,version:1,fields,uncertain:false}
  writeNativeDraft(storage,{...original,credential:'credential'})
  assert.equal(values.size,2)
  const serialized=[...values.values()].find(value=>value!=='credential')
  assert.doesNotMatch(serialized,/Original|original-key|credential/)
  assert.deepEqual(listNativeDrafts(storage,owner),[original])
  assert.equal(readNativeDraft(storage,{...owner,contextId:'duplicated-tab'},original.kind,original.target),undefined)
  assert.equal(readNativeDraft(storage,{...owner,profileId:'other-profile'},original.kind,original.target),undefined)
  assert.equal(readNativeDraft(storage,owner,original.kind,'wrong-entity'),undefined)
  assert.equal(reviewNativeDraft(original,owner,4,true),'ready')
  assert.equal(reviewNativeDraft(original,{...owner,generation:'g2'},4,true),'review')
  assert.equal(reviewNativeDraft(original,owner,5,true),'review')
  assert.equal(reviewNativeDraft(original,owner,4,false),'unavailable')
  const uncertain={...original,uncertain:true}
  writeNativeDraft(storage,uncertain)
  removeNativeDraft(storage,original)
  assert.deepEqual(readNativeDraft(storage,owner,original.kind,original.target),uncertain)
  assert.throws(()=>writeNativeDraft(storage,{...original,fields:{body:'x'.repeat(8193)}}),/Invalid native draft/)
  assert.throws(()=>writeNativeDraft({...storage,setItem:()=>{throw new Error('quota')}},original),/quota/)
  removeNativeDraft(storage,uncertain)
  assert.equal(readNativeDraft(storage,owner,original.kind,original.target),undefined)
  assert.equal(values.get('portfolio.session'),'credential')
})

test('native draft recovery needs explicit review after context verification and retains uncertain writes',async t=>{
  const bundle=await build({logLevel:'error',ssr:{noExternal:true},build:{ssr:'test/render.ts',write:false,minify:false}})
  const code=bundle.output.find(output=>output.type==='chunk' && output.isEntry).code
  const {nativeDraftEditor}=await import('data:text/javascript;base64,'+Buffer.from(code).toString('base64'))
  const values=new Map([['portfolio.session','credential']])
  const storage={
    getItem:key=>values.get(key) ?? null,
    setItem:(key,value)=>values.set(key,value),
    removeItem:key=>values.delete(key),
  }
  const previousWindow=Object.getOwnPropertyDescriptor(globalThis,'window')
  const previousStorage=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'window',{configurable:true,value:{sessionStorage:storage}})
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:storage})
  t.after(()=>{
    if(previousWindow)Object.defineProperty(globalThis,'window',previousWindow)
    else delete globalThis.window
    if(previousStorage)Object.defineProperty(globalThis,'sessionStorage',previousStorage)
    else delete globalThis.sessionStorage
  })
  let context={contextId:'tab',profileId:'profile',generation:'g1'}
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    assert.equal(path,'/api/client-context')
    assert.equal(init.headers.get('Authorization'),'Bearer credential')
    return new Response(JSON.stringify(context))
  })
  const first=nativeDraftEditor()
  await first.begin('notes-edit','note',8,{body:'Original note',label:'Current label'})
  first.capture({body:'Unapplied note',label:'Current label'})
  const uncertain=first.submitting({body:'Unapplied note',label:'Current label'})
  assert.ok(uncertain?.uncertain)
  first.detach()

  context={...context,generation:'g2'}
  const second=nativeDraftEditor()
  await second.begin('notes-edit','note',9,{body:'New stored note',label:'Updated label'})
  const candidate=second.candidate
  assert.ok(candidate)
  assert.deepEqual(candidate.fields,{body:'Unapplied note'})
  context={...context,contextId:'other-tab'}
  assert.equal(await second.canPreview(candidate),false)
  context={...context,contextId:'tab'}
  assert.equal(await second.canPreview(candidate),true)
  const applied=[]
  await second.recover(candidate,9,true,false,input=>applied.push(input))
  assert.deepEqual(applied,[])
  await second.recover(candidate,9,true,true,input=>applied.push(input))
  assert.deepEqual(applied,[{body:'Unapplied note'}])
  const confirmed=second.submitting({body:'Unapplied note',label:'Updated label'})
  assert.equal(confirmed.generation,'g2')
  assert.equal(confirmed.revision,9)
  assert.equal(second.clearWritten(confirmed),true)
  const third=nativeDraftEditor()
  await third.begin('notes-edit','note',9,{body:'New stored note'})
  assert.equal(third.candidate,undefined)
})

test('owner session confirmation keeps passwords transient and restores focus after revocation settles', () => {
  const access=readFileSync(new URL('../src/PrimaryAccess.svelte',import.meta.url),'utf8')
  const sessions=readFileSync(new URL('../src/PrimarySessions.svelte',import.meta.url),'utf8')
  parse(access,{modern:true})
  parse(sessions,{modern:true})
  assert.match(access,/<input [^>]*type="password"[^>]*disabled=\{busy\}/)
  assert.match(access,/const value=password\s*password=''\s*await signIn\(value,protectedTransport && remember\)/)
  assert.match(sessions,/<input [^>]*type="password"[^>]*disabled=\{pending\}/)
  assert.match(sessions,/const secret=password\s*password=''\s*pending=true[\s\S]*?await revokeOwnerSession\(secret,/)
  assert.match(sessions,/if\(choice.all \|\| choice.current\)\{\s*operation=undefined\s*await sessionEnded/)
  assert.match(sessions,/notice='Session ended\.'\s*void cancel\(\)/)
  assert.match(sessions,/void tick\(\).then\(\(\)=>\{if\(live\)field\?\.focus\(\)\}\)\s*\}finally\{pending=false\}/)
})

test('primary polling serializes requests, resnapshots gaps and observes recovery previews without a cursor change', async t => {
  const {pollPrimaryChanges}=await import('../src/primary-poll.ts')
  t.mock.timers.enable({apis:['setTimeout']})
  const cursors=[]
  const previews=[]
  let respond
  let reject
  let snapshots=0
  let faults=0
  const turn=async()=>{await Promise.resolve();await Promise.resolve();await Promise.resolve()}
  const stop=pollPrimaryChanges({
    read:cursor=>{
      cursors.push(cursor)
      return new Promise((resolve,fail)=>{respond=resolve;reject=fail})
    },
    resnapshot:async active=>{assert.equal(active(),true);snapshots++;return true},
    observed:change=>previews.push(change.replacementPreview),
    failed:()=>{faults++},
    ready:()=>true,
    interval:10,
  })
  t.after(stop)
  assert.deepEqual(cursors,[0])
  t.mock.timers.tick(100)
  assert.deepEqual(cursors,[0])
  respond({cursor:5,changed:false,gap:true,replacementPreview:false})
  await turn()
  assert.equal(snapshots,1)
  t.mock.timers.tick(10)
  assert.deepEqual(cursors,[0,5])
  reject(new TypeError('Connection lost'))
  await turn()
  assert.equal(faults,1)
  t.mock.timers.tick(10)
  assert.deepEqual(cursors,[0,5,0])
  respond({cursor:5,changed:false,gap:false,replacementPreview:true})
  await turn()
  assert.equal(snapshots,2)
  t.mock.timers.tick(10)
  assert.deepEqual(cursors,[0,5,0,5])
  respond({cursor:5,changed:false,gap:false,replacementPreview:false})
  await turn()
  assert.deepEqual(previews,[false,true,false])
  t.mock.timers.tick(10)
  stop()
  respond({cursor:6,changed:true,gap:false,replacementPreview:true})
  await turn()
  t.mock.timers.tick(100)
  assert.equal(snapshots,2)
  assert.deepEqual(cursors,[0,5,0,5,5])
  assert.deepEqual(previews,[false,true,false])
})

test('Primary recovery preview stays in its current scope and maintenance has distinct feedback', async () => {
  const app=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8')
  const {recoveryError}=await import('../src/recovery-ui.ts')
  const {RequestError}=await import('../src/request-error.ts')
  parse(app,{modern:true})
  assert.match(app,/const identity=pollOwner\s*previewOwner=''/)
  assert.match(app,/return untrack\(\(\)=>pollPrimaryChanges\(/)
  assert.match(app,/if\(continuing\(\)\)previewOwner=change\.replacementPreview\?identity:''/)
  assert.match(app,/role="status">\s*\{#if previewOwner && previewOwner===pollOwner && !primaryStatus && !choices\}[\s\S]*?Editing can continue\./)
  assert.match(app,/err.status===503 && err.message==='profile_maintenance'\)\{\s*primaryStatus='maintenance'/)
  assert.match(recoveryError(new RequestError(503,'profile_maintenance'),'restore the profile'),/unavailable for maintenance/)
})

test('Primary chooser refreshes previous work and requires explicit resume or discard', () => {
  const app=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8')
  const chooser=readFileSync(new URL('../src/PrimaryAccess.svelte',import.meta.url),'utf8')
  const inactive=readFileSync(new URL('../src/PrimaryInactiveContexts.svelte',import.meta.url),'utf8')
  for(const component of [app,chooser,inactive])parse(component,{modern:true})
  assert.match(chooser,/<PrimaryInactiveContexts[\s\S]*?No profiles are currently available\./)
  assert.match(chooser,/if\(profiles\)\(heading \?\? chooser \?\? refreshButton\)\?\.focus\(\)/)
  assert.match(app,/function refreshPrimaryProfiles\(\)\{\s*await perform\(async\(\)=>\{choices=await primaryProfiles\(\)\}\)\s*await tick\(\)\s*access\?\.focusAccess\(\)\s*\}/)
  assert.match(app,/await resumeInactiveContext\(work.contextId,work.profileId\)/)
  assert.match(inactive,/setInterval\([\s\S]*?refresh\(\)[\s\S]*?3000\)/)
  assert.match(inactive,/Unsaved drafts in this browser/)
  assert.match(inactive,/disabled=\{locked \|\| !work.browserAvailable\} onclick=\{\(\)=>claim\(work\)\}/)
  assert.doesNotMatch(inactive,/\{work.contextId\}|\{work.profileId\}/)
  assert.match(inactive,/if\(locked \|\| !confirmation \|\| !password\)return[\s\S]*?password=''[\s\S]*?await forgetInactiveContext\(contextId,secret,\(\)=>discardPreviousWorkDrafts\(work\)\)/)
  assert.match(inactive,/err.message==='environment_conflict'\)[\s\S]*?unpublished Project/)
  assert.match(chooser,/choosingLocked=\$derived\(busy \|\| retiring\)/)
})

test('Primary profile deletion uses both exact name and fresh password while standalone keeps its name confirmation', () => {
  const profile=readFileSync(new URL('../src/ProfileManager.svelte',import.meta.url),'utf8')
  const menu=readFileSync(new URL('../src/SystemMenu.svelte',import.meta.url),'utf8')
  parse(profile,{modern:true})
  parse(menu,{modern:true})
  assert.match(menu,/<ProfileManager[^>]*\{primary\}/)
  assert.match(profile,/\{#if primary\}\s*<label for="delete-profile-password">Current owner password/)
  assert.match(profile,/confirmation!==profile.name \|\| \(primary && \(!password \|\| !profile.generation\)\)/)
  assert.match(profile,/deletion.generation===target.generation && deletion.revision===target.revision/)
  assert.match(profile,/const secret=primary\?password:undefined\s*password=''[\s\S]*?await deleteProfile\(profile,exactName,secret\)/)
  assert.match(profile,/data-cancel-editor disabled=\{busy\} onclick=\{cancelDeletion\}/)
  assert.match(profile,/err.message==='environment_conflict'\)deleteError='This profile is open/)
})
