import test from 'node:test'
import {readFileSync} from 'node:fs'
import {adjacentPlacements,deletionText,focusCaption,focusLabel,FocusGesture,handledPointerClick,projectRectangle,reboundRectangle,resizeHandles} from '../src/focus-geometry.ts'
import {createFocusAttempt,GenesisAttempt,initialFocusPosition,revealFocusView,validGenesis} from '../src/focus-genesis.ts'
import {editorBounds,textDraft,textCommand,reconcileText,reviewText} from '../src/focus-text.ts'
import {focusV1,RequestError} from '../src/api.ts'
import assert from 'node:assert/strict'
import {handleProjectReturnKey} from '../src/shell.ts'
import {handleProjectBack} from '../src/project-keys.ts'
import {build} from 'vite'
import {saveViewport,writeWorkspace,readProjects,createProject,renameProject,deleteProject,launchProject,returnFromProject} from '../src/api.ts'

test('native Project adapter sends record and environment revisions with the authenticated request',async t=>{
  const calls=[]
  const previous=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=> 'synthetic'}})
  t.after(()=>{if(previous)Object.defineProperty(globalThis,'sessionStorage',previous);else delete globalThis.sessionStorage})
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    assert.equal(init.headers.get('Authorization'),'Bearer synthetic')
    calls.push([path,init.method,init.body && JSON.parse(init.body)])
    return init.method==='DELETE'?new Response(null,{status:204}):Response.json({})
  })
  const p={id:'project',name:'Plan',revision:3}
  await readProjects()
  await createProject('Plan')
  await renameProject(p,'Updated')
  await launchProject(p,{projectId:'',revision:4})
  await returnFromProject({projectId:p.id,revision:5})
  await deleteProject(p,'Plan')
  await writeWorkspace({projectId:p.id,revision:6},2,{action:'move',id:'w',step:-1})
  await saveViewport({projectId:p.id,revision:6},'w',2,{x:500,y:204,height:540,zoom:1.25,revision:1})
  assert.deepEqual(calls,[
    ['/api/projects','GET',undefined],['/api/projects','POST',{name:'Plan'}],
    ['/api/projects','PATCH',{id:p.id,name:'Updated',revision:3}],
    ['/api/projects/launch','POST',{id:p.id,revision:3,environmentRevision:4}],
    ['/api/projects/return','POST',{id:p.id,environmentRevision:5}],
    ['/api/projects','DELETE',{id:p.id,revision:3,confirmation:'Plan'}],
    ['/api/workspaces','POST',{action:'move',id:'w',step:-1,projectId:p.id,environmentRevision:6,revision:2}],
    ['/api/workspaces/viewport','PUT',{projectId:p.id,environmentRevision:6,workspaceId:'w',workspaceRevision:2,x:500,y:204,height:540,zoom:1.25,revision:1}]
  ])
})

// SSR compiles the same Svelte components used by the installed application.
let rendering
function projectComponents(){
  return rendering ??= build({logLevel:'error',ssr:{noExternal:true},build:{ssr:'test/project-render.ts',write:false,minify:false}})
    .then(bundle=>{
      const chunk=bundle.output.find(x=>x.type==='chunk' && x.isEntry)
      return import('data:text/javascript;base64,'+Buffer.from(chunk.code).toString('base64'))
    })
}

test('Project components render mode controls, explicit actions and an escaped empty environment offline',async()=>{
  const rendered=await projectComponents()
  const placement=rendered.placement()
  assert.match(placement.body,/<div [^>]*style="[^"]*width: 480px;[^"]*height: 320px;[^"]*">\s*<button[^>]*aria-label="Create Focus right of selected Focus"[^>]*>\+<\/button>/)
  assert.equal((placement.body.match(/<button/g) ?? []).length,1)
  const env=rendered.environment()
  assert.match(env,/<button[^>]*aria-disabled="true"[^>]*data-role="project-back"[^>]*aria-label="Back"[^>]*>‹<\/button>/)
  assert.doesNotMatch(env,/Return to System Menu|‹ Menu/)
  assert.match(env,/Project environment/)
  for (const menu of ['Project','Workspace','Focus','View']) assert.ok(env.includes('data-menu="'+menu+'"'))
  assert.match(env,/aria-label="Workspace tools"/)
  assert.match(env,/>Tasks<.*>Elements</s)
  const pending=rendered.environment(1,true)
  assert.doesNotMatch(pending,/aria-label="Create Workspace"|>Delete Workspace…<|>Move right</)
  assert.match(pending,/>Rename</)
  assert.match(env,/aria-label="Workspaces"/)
  assert.match(env,/aria-current="true"/)
  assert.match(env,/Workspace 1 canvas/)
  assert.match(env,/Return to origin/)
  assert.match(env,/type="range" aria-label="Workspace zoom"/)
  assert.match(env,/aria-label="Zoom out"/)
  assert.match(env,/aria-label="Zoom in"/)
  assert.match(env,/<select[^>]*aria-label="Project mode"/)
  assert.match(env,/<option value="build"[^>]*>Build<\/option>\s*<option value="view"[^>]*>View<\/option>/)
  assert.doesNotMatch(env,/\d+%<\//)
  assert.match(env,/aria-label="Create Workspace"/)
  assert.match(env,/<button disabled[^>]*>Delete Workspace/)
  assert.match(env,/&lt;Plan/)
  assert.match(env,/>\+ Focus</)
  assert.doesNotMatch(env,/<Plan>|Focus Genesis/)
  const genesis=rendered.genesisForm('</textarea><script>example</script>',false)
  assert.equal((genesis.match(/ · deferred/g) ?? []).length,0)
  for(const tool of ['Kanban','Table','Milestone','Reminder/List'])assert.match(genesis,new RegExp('aria-pressed="false"[^>]*>'+tool+'</button>'))
  assert.match(genesis,/aria-pressed="true"[^>]*>Text</)
  assert.match(genesis,/&lt;script>/)
  assert.doesNotMatch(genesis,/<script>example/)
  assert.doesNotMatch(genesis,/Focus name|Focus Genesis|genesis-name/i)
  const unnamed={...focusFixture.detail,focus:{...focusFixture.detail.focus,name:''}}
  const element=unnamed.elements[0]
  const editor=rendered.editor({...unnamed,elements:[
    {...element,body:'</textarea><script>edit</script>'},
    {...element,id:'other',order:1,rect:{x:-80,y:600,width:160,height:96},body:'Another Text'}
  ]},focusFixture.scope)
  assert.match(editor,/aria-label="Focus Editor"/)
  assert.match(editor,/aria-label="Element composition"/)
  assert.match(editor,/style="left: 104px; top: 24px; width: 480px; height: 320px;"/)
  assert.match(editor,/style="left: 24px; top: 624px; width: 160px; height: 96px;"/)
  assert.match(editor,/aria-label="Text body"/)
  assert.match(editor,/&lt;script>edit/)
  assert.doesNotMatch(editor,/<script>edit|Unnamed|>Expand</)
  assert.match(editor,/aria-label="Editor actions"[\s\S]*?>Apply<[\s\S]*?>Done<[\s\S]*?>Cancel</)
  assert.match(editor,/>Another Text</)
  const card=rendered.card(unnamed)
  assert.ok(card.includes(focusLabel(unnamed.focus)))
  assert.match(card,/aria-label="Actions for /)
  const visibleCard=card.replace(/<[^>]*>/g,'')
  assert.doesNotMatch(visibleCard,/Unnamed|01900000|[0-9a-f]{8}-[0-9a-f]{4}/)
  assert.match(rendered.card(focusFixture.detail),/>Draft</)
  assert.equal((card.match(/aria-label="Resize /g) ?? []).length,8)
  assert.equal((card.match(/data-handle="move"/g) ?? []).length,1)
  assert.match(card,/<button[^>]*data-handle="move"[^>]*data-focus-actions="[^"]+"[^>]*>…<\/button>/)
  assert.doesNotMatch(card,/⠿/)
  assert.match(rendered.genesisForm('',true),/Keep editing[\s\S]*Discard[\s\S]*Create/)

})

test('Project return honors remapped activation, suppresses repeats and leaves the Overlay shortcut available',()=>{
  const bindings={Enter:'k','/':'o'}
  function press(key,repeat=false,ctrlKey=false){
    let activations=0, prevented=false
    handleProjectReturnKey({key,repeat,ctrlKey,preventDefault(){prevented=true}},bindings,()=>activations++)
    return [activations,prevented]
  }
  assert.deepEqual(press('k'),[1,true])
  assert.deepEqual(press('k',true),[0,true])
  assert.deepEqual(press('Enter',true),[0,true])
  for(const key of ['Enter',' ','Tab','o'])assert.deepEqual(press(key),[0,false])
  assert.deepEqual(press('k',false,true),[0,false])
})

test('Project Escape and remapped Back cancel one active interaction per press',()=>{
  const bindings={Escape:'b','/':'o'}
  const pending=['expanded pan','expanded Focus']
  function press(key,{textEntry=false,overlay=false,...flags}={}){
    const effects=[]
    const event={key,...flags,preventDefault:()=>effects.push('prevent'),stopPropagation:()=>effects.push('stop')}
    handleProjectBack(event,bindings,textEntry,overlay,()=>{
      if(!pending.length)return false
      effects.push(pending.shift())
      return true
    })
    return effects
  }
  for(const flags of [{textEntry:true},{textEntry:true,repeat:true},{isComposing:true},{defaultPrevented:true},
    {altKey:true},{metaKey:true},{ctrlKey:true},{shiftKey:true},{overlay:true}])assert.deepEqual(press('b',flags),[])
  for(const key of ['Tab','o','Enter',' '])assert.deepEqual(press(key),[])
  assert.deepEqual(press('b'),['expanded pan','prevent','stop'])
  assert.deepEqual(press('b',{repeat:true}),['prevent','stop'])
  assert.deepEqual(press('Escape',{isComposing:true}),[])
  assert.deepEqual(press('Escape',{overlay:true}),[])
  assert.deepEqual(press('b'),['expanded Focus','prevent','stop'])
  pending.push('Text editor')
  assert.deepEqual(press('b',{textEntry:true}),[])
  assert.deepEqual(press('Escape',{textEntry:true}),['Text editor','prevent','stop'])
  assert.deepEqual(press('b'),[])
})

test('header Back reaches the existing dirty Editor decision before an expanded Focus can collapse',()=>{
  const source=name=>readFileSync(new URL('../src/'+name+'.svelte',import.meta.url),'utf8')
  const project=source('ProjectEnvironment'),focuses=source('ProjectFocuses'),editor=source('FocusEditor')
  assert.match(project,/<button bind:this=\{back\}[^>]*onclick=\{\(\)=>\{if\(canBack && !overlay\)cancelActive\(\)\}\}/)
  assert.match(project,/function cancelActive\(\)\{[^]*?return focuses\?\.escape\(false\)/)
  assert.match(focuses,/export function escape\(repeated: boolean\) \{\s*if\(editorView\)return editorView\.escape\(repeated\)\s*if\(expanded\)/)
  assert.match(editor,/export function escape\(repeat:boolean\)\{[^]*?else void navigate\(\)/)
  assert.match(editor,/if\(!await guard\(\) \|\| !live\)return\s*if\(!elementId\)\{close\(\)/)
  assert.match(editor,/if\(pending && !await pending\)return false/)
  assert.match(editor,/if\(!hasInput\)return true[^]*?prompting=true[^]*?return decision \?\? false/)
})

test('a transition waits for the last pan and zoom, sending each with its acknowledged revision',async()=>{
  const {ViewportWriter}=await import('../src/viewport.ts')
  const writes=[],replies=[]
  const at=(x,y,zoom)=>({x,y,zoom,height:540})
  const writer=new ViewportWriter({...at(0,0,1),revision:1}, view=>{
    writes.push(view)
    return new Promise(resolve=>replies.push(()=>resolve({...view,revision:view.revision+1})))
  })
  void writer.move(at(10,2,1))
  void writer.move(at(30,12,1.25))
  const resized={x:70,y:42,zoom:2,height:640}
  const finished=writer.move(resized)
  assert.equal(writer.flush(),finished)
  assert.equal(writes.length,1)
  replies.shift()()
  await Promise.resolve()
  assert.deepEqual(writes,[{...at(10,2,1),revision:1},{...resized,revision:2}])
  replies.shift()()
  await finished
  assert.equal(writer.adopt({...at(0,0,1),revision:1}),false)
  assert.equal(writer.adopt({...at(5,6,1.5),revision:4}),true)
})

test('a rejected viewport write stops queued edits until authoritative reload',async()=>{
  const {ViewportWriter}=await import('../src/viewport.ts')
  let attempts=0
  const at=(x,y,zoom)=>({x,y,zoom,height:540})
  const writer=new ViewportWriter({...at(0,0,1),revision:1},async()=>{attempts++;throw Error('stale')})
  const save=writer.move(at(10,2,1))
  assert.equal(writer.move(at(20,10,1)),save)
  await assert.rejects(save,/stale/)
  await assert.rejects(writer.flush(),/Reload/)
  assert.equal(attempts,1)
})

test('viewport fits the measured desktop scrollport on restore, resize and every slider position',async()=>{
  const {restored,minimumScale,maximumScale,zoomAt,canvasHeight,scrollWindow,maxOrigin}=await import('../src/viewport.ts')
  for(const [width,contentHeight] of [[1024,600],[1280/1.25,800/1.25],[1920,1080]]){
    for(let h=1;h<=contentHeight;h++){
      const min=minimumScale(h),max=maximumScale(h)
      const view=restored({x:350,y:1000,zoom:.2,height:200},h)
      assert.ok(view.x>=0 && view.y>=0 && view.y+h/view.zoom<=canvasHeight+1e-9)
      for(const level of [0,1,25,50,75,99,100]){
        const {pose}=zoomAt(view,min+(max-min)*level/100,width/2,h/2)
        assert.ok(pose.zoom>=min && pose.zoom<=max)
        assert.ok(pose.y>=0 && pose.y+h/pose.zoom<=canvasHeight+1e-9)
        if(level===0)assert.equal(pose.y,0)
      }
      for(const x of [0,240000,maxOrigin]){
        const window=scrollWindow(x,min,width)
        assert.ok(window.width<200000)
        assert.equal(Math.round((window.start+window.offset)/min),x)
      }
      // Schema 9 saved zoom relative to its scrollport, without dimensions.
      assert.equal(restored({x:50,y:0,zoom:75,height:0},h).zoom,min)
      assert.equal(restored({x:50,y:0,zoom:150,height:0},h).zoom,min*150/100)
    }
  }
})

test('drag, directional bindings, zoom shortcuts and wheel respect canvas ownership',async()=>{
  const {dragView,canvasKey,wheelFactor,zoomAt}=await import('../src/viewport.ts')
  const view={x:200,y:300,zoom:1,height:540}
  assert.deepEqual(dragView(view,25,-17).pose,{...view,x:175,y:317})
  const bindings={ArrowLeft:'h',ArrowRight:'l',ArrowUp:'k',ArrowDown:'j','/':'o'}
  for(const [key,action] of [['h','ArrowLeft'],['l','ArrowRight'],['k','ArrowUp'],['j','ArrowDown'],['+','closer'],['-','farther']]){
    assert.equal(canvasKey({key},bindings),action)
  }
  for(const event of [{key:'ArrowUp'},{key:'o'},{key:'+',ctrlKey:true},{key:'l',isComposing:true},{key:'-',defaultPrevented:true}])assert.equal(canvasKey(event,bindings),undefined)
  assert.ok(wheelFactor(1,1,540)<1 && wheelFactor(-1,0,540)>1)
  assert.equal(wheelFactor(16,0,540),wheelFactor(1,1,540))
  assert.equal(wheelFactor(540,0,540),wheelFactor(1,2,540))
  const zoomed=zoomAt(view,2,200,100).pose
  assert.equal(zoomed.x+200/zoomed.zoom,view.x+200/view.zoom)
  assert.equal(zoomed.y+100/zoomed.zoom,view.y+100/view.zoom)
})

test('boundary direction and rebound frames keep the entire viewport legal',async()=>{
  const {fitView,rebound}=await import('../src/viewport.ts')
  for(const [x,y,scale,want] of [[-10,20,1,['left']],[25,-10,1,['top']],[25,600,1,['bottom']],[-1,-1,1,['left','top']],[20,0,.4,['far']],[20,0,3,['near']]]){
    const {pose,edges}=fitView(x,y,scale,540)
    assert.deepEqual(edges,want)
    for(const t of [0,.3,1,.6,0]){
      const frame=rebound(pose,edges,t)
      assert.ok(frame.x>=0 && frame.y>=0 && frame.y+540/frame.zoom<=1080)
      if(t===0)assert.deepEqual(frame,pose)
    }
  }
})

test('a bounded interval projects legal placement and size without coupling the axes',async()=>{
  const {fitAxis}=await import('../src/viewport.ts')
  assert.deepEqual(fitAxis(800,320,1080),{value:760,span:320,edge:1})
  assert.deepEqual(fitAxis(20,1400,1080),{value:0,span:1080,edge:1})
  assert.deepEqual(fitAxis(-5,320,1080),{value:0,span:320,edge:-1})
})

test('vertical input is silent until there is a second legal Y origin',async()=>{
  const {minimumScale,fitView,dragView,rebound}=await import('../src/viewport.ts')
  const height=1079
  for(const zoom of [minimumScale(height),height/1079.5]){
    const view={x:80,y:0,zoom,height}
    for(const dy of [-80,80]){
      const keyPan=fitView(view.x,dy,zoom,height)
      const drag=dragView(view,0,dy)
      for(const result of [keyPan,drag]){
        assert.deepEqual(result.pose,view)
        assert.deepEqual(result.edges,[])
        assert.ok(result.verticalClamped)
      }
      const diagonal=dragView(view,-24,dy)
      assert.equal(diagonal.pose.x,Math.round(80+24/zoom))
      assert.equal(diagonal.pose.y,0)
      assert.deepEqual(diagonal.edges,[])
      const left=dragView(view,200,dy)
      assert.deepEqual(left.edges,['left'])
      const frame=rebound(left.pose,left.edges,1)
      assert.ok(frame.x>0)
      assert.equal(frame.y,0)
    }
    assert.deepEqual(fitView(80,-80,minimumScale(height)/2,height).edges,['far'])
  }
  const zoom=height/1079
  const top=fitView(80,-20,zoom,height)
  const bottom=fitView(80,20,zoom,height)
  assert.deepEqual(top.edges,['top'])
  assert.deepEqual(bottom.edges,['bottom'])
  assert.equal(rebound(top.pose,top.edges,1).y,1)
  assert.equal(rebound(bottom.pose,bottom.edges,1).y,0)
  // The same scale on a taller scrollport locks the axis again.
  assert.deepEqual(fitView(80,20,zoom,height+1).edges,[])
})

const focusFixture=JSON.parse(readFileSync(new URL('../../docs/contracts/fixtures/focus-v1.json',import.meta.url)))

test('Genesis placement uses measured logical extents and preserves the camera across rebasing and narrow views',()=>{
  const view={x:100,y:20,height:500,zoom:1}
  assert.deepEqual(initialFocusPosition(view,680),{x:200,y:110})
  assert.deepEqual(initialFocusPosition({...view,x:2**35,zoom:2},600),{x:2**35,y:20})
  assert.deepEqual(initialFocusPosition({...view,x:2**40,y:810,zoom:2},1600),{x:2**40,y:760})
  assert.deepEqual(initialFocusPosition(view,481),{x:101,y:110})
  assert.deepEqual(view,{x:100,y:20,height:500,zoom:1})
})

test('Genesis accepts an empty Text Element and applies the UTF-8 body limit',()=>{
  assert.equal(validGenesis(''),true)
  assert.equal(validGenesis('🟢'.repeat(4096)),true)
  assert.equal(validGenesis('🟢'.repeat(4096)+'a'),false)
  assert.equal(validGenesis('\ud800'),false)
})

test('a lost Genesis response reconciles with the original receipt without a second create',async()=>{
  const f=focusFixture, calls=[]
  const api={
    async genesis(scope,command){calls.push('create');assert.deepEqual(scope,f.scope);assert.deepEqual(command,f.genesis);throw Error('response lost')},
    async receipt(scope,id){calls.push('receipt');assert.deepEqual(scope,f.scope);assert.equal(id,f.genesis.requestId);return f.receipt}
  }
  assert.deepEqual(await new GenesisAttempt(f.genesis).submit(api,f.scope),f.receipt)
  assert.deepEqual(calls,['create','receipt'])
})

test('an absent receipt permits only the same frozen Genesis payload on retry',async()=>{
  const f=focusFixture, calls=[]
  let submissions=0
  const input={...f.genesis}, attempt=new GenesisAttempt(input)
  input.body='changed'
  const api={
    async genesis(scope,command){
      calls.push('create')
      assert.deepEqual(command,f.genesis)
      if(++submissions===1)throw Error('interrupted')
      return f.receipt
    },
    async receipt(){calls.push('receipt');throw new RequestError(404,'focus_not_found')}
  }
  await assert.rejects(attempt.submit(api,f.scope),/interrupted/)
  assert.deepEqual(await attempt.submit(api,f.scope),f.receipt)
  assert.deepEqual(calls,['create','receipt','receipt','create'])
})

test('stale scope during receipt lookup retains the uncertain key and never resubmits',async()=>{
  const f=focusFixture, attempt=new GenesisAttempt(f.genesis)
  let writes=0
  const api={
    async genesis(){writes++;throw Error('lost')},
    async receipt(){throw new RequestError(409,'stale_revision')}
  }
  await assert.rejects(attempt.submit(api,f.scope),/stale_revision/)
  await assert.rejects(attempt.submit(api,f.scope),/stale_revision/)
  assert.equal(attempt.rejected,false)
  assert.equal(writes,1)
  api.receipt=async()=>f.receipt
  assert.deepEqual(await attempt.submit(api,{...f.scope,workspaceRevision:3}),f.receipt)
  assert.equal(writes,1)
})

test('a Workspace transfer during receipt reconciliation prevents a late replay',async()=>{
  const f=focusFixture, attempt=new GenesisAttempt(f.genesis)
  let active=true,writes=0
  const api={
    async genesis(){writes++;throw Error('interrupted')},
    async receipt(){throw new RequestError(404,'focus_not_found')}
  }
  await assert.rejects(attempt.submit(api,f.scope),/interrupted/)
  api.receipt=async()=>{active=false;throw new RequestError(404,'focus_not_found')}
  await assert.rejects(attempt.submit(api,f.scope,()=>active),/Workspace changed/)
  assert.equal(writes,1)
})

test('all resize handles move only their edges and anchor the others',()=>{
  const rect={x:100,y:150,width:480,height:320}
  for(const handle of resizeHandles){
    const {rect:r,edges}=projectRectangle(rect,handle,17,-13)
    assert.deepEqual(edges,[])
    assert.equal(r.x,rect.x+(handle.includes('w')?17:0))
    assert.equal(r.y,rect.y+(handle.includes('n')?-13:0))
    assert.equal(r.x+r.width,rect.x+rect.width+(handle.includes('e')?17:0))
    assert.equal(r.y+r.height,rect.y+rect.height+(handle.includes('s')?-13:0))
  }
})

test('every edge, corner and movement preview and rebound stays inside the numeric bounds',()=>{
  for(const handle of ['move',...resizeHandles]){
    for(const x of [0,2**40])for(const y of [0,984]){
      const rect={x,y,width:160,height:96}
      for(const dx of [-2500,2500])for(const dy of [-2500,2500]){
        const result=projectRectangle(rect,handle,dx,dy)
        const nudge=reboundRectangle(result.rect,handle,result.edges,5)
        for(const r of [result.rect,nudge]){
          assert.ok(r.x>=0 && r.x<=2**40 && r.width>=160 && r.x+r.width<=Number.MAX_SAFE_INTEGER)
          assert.ok(r.y>=0 && r.height>=96 && r.y+r.height<=1080)
          if(handle==='move'){assert.equal(r.width,160);assert.equal(r.height,96)}
        }
      }
    }
  }
  const huge={x:8,y:0,width:Number.MAX_SAFE_INTEGER-8,height:96}
  assert.deepEqual(projectRectangle(huge,'e',20,0),{rect:huge,edges:['right']})
})

test('pointer deltas preserve subunit input across rebasing and release pressure independently on each axis',()=>{
  for(const x of [10,2**35]){
    const focus={...focusFixture.detail.focus,rect:{x,y:0,width:480,height:320}}
    const drag=new FocusGesture(focus,'move',3,900,350,2)
    drag.update(900.4,345)
    assert.deepEqual(drag.edges,['top'])
    assert.equal(drag.changed,false)
    drag.update(901.2,347)
    assert.deepEqual(drag.rect,{x:x+1,y:1,width:480,height:320})
    assert.deepEqual(focus.rect,{x,y:0,width:480,height:320})
  }
})

test('unnamed Focus labels and destructive confirmations distinguish complete identities',()=>{
  const focus={...focusFixture.detail.focus,name:''}
  const other={...focus,id:focus.id.slice(0,-1)+'5'}
  assert.notEqual(focusLabel(focus),focusLabel(other))
  assert.equal(deletionText(focus),focus.id)
  assert.equal(deletionText({...focus,name:'Plan'}),'Plan')
})

test('only completion by the owning pointer emits the final revision-bound rectangle once',()=>{
  const focus=focusFixture.detail.focus
  const start=()=>new FocusGesture(focus,'se',7,100,90,2)
  const gesture=start()
  gesture.update(110,94)
  assert.equal(gesture.finish(9,220,240),undefined)
  assert.deepEqual(gesture.finish(7,112,96),{focus,rect:{...focus.rect,width:486,height:323}})
  assert.equal(gesture.finish(7,115,100),undefined)
  const cancelled=start()
  cancelled.update(110,94)
  cancelled.cancel()
  assert.equal(cancelled.finish(7,112,96),undefined)
  assert.equal(start().finish(7,100,90),undefined)
})

test('the combined card control treats a click, a drag and cancellation as exclusive outcomes',()=>{
  const focus={...focusFixture.detail.focus,rect:{x:2**35,y:0,width:480,height:320}}
  const press=()=>new FocusGesture(focus,'move',12,100,100,2,true)
  const click=press()
  click.update(103,102)
  assert.equal(click.changed,false)
  assert.equal(click.finish(13,120,120),undefined)
  assert.deepEqual(click.finish(12,103,102),{focus,openActions:true})
  assert.equal(click.finish(12,103,102),undefined)

  const drag=press()
  drag.update(103,104)
  assert.equal(drag.awaitingClick,false)
  assert.deepEqual(drag.finish(12,110,108),{focus,rect:{...focus.rect,x:focus.rect.x+5,y:4}})
  const returned=press()
  returned.update(120,100)
  assert.equal(returned.finish(12,100,100),undefined)
  assert.equal(press().finish(12,100,75),undefined) // Drag against the upper bound.
  for(const delta of [0,30]){
    const cancelled=press()
    cancelled.update(100+delta,100)
    cancelled.cancel()
    assert.equal(cancelled.finish(12,100+delta,100),undefined)
  }
  assert.equal(handledPointerClick(12,{pointerId:12,pointerType:'touch',detail:1}),true)
  assert.equal(handledPointerClick(12,{pointerId:11,pointerType:'mouse',detail:1}),false)
  assert.equal(handledPointerClick(12,{detail:1},12),true)
  assert.equal(handledPointerClick(12,{detail:1},11),false)
  assert.equal(handledPointerClick(12,{pointerType:'',detail:0}),false)
  assert.equal(handledPointerClick(undefined,{pointerId:12,pointerType:'mouse',detail:1}),false)
})

test('unnamed selector captions disambiguate matching suffixes and preserve existing names',()=>{
  const record=focusFixture.detail.focus
  const records=['1000001','2000001'].map(suffix=>({...record,name:'',id:record.id.slice(0,-7)+suffix}))
  assert.notEqual(focusCaption(records[0],records),focusCaption(records[1],records))
  assert.equal(focusCaption(record,[record,...records]),record.name)
})

test('adjacent creation offers legal non-overlapping right and lower rectangles',()=>{
  const source={...focusFixture.detail.focus,rect:{x:10,y:20,width:480,height:320}}
  const positions=adjacentPlacements(source,[source])
  assert.deepEqual(positions,[{side:'right',x:514,y:20},{side:'below',x:10,y:364}])
  const neighbor={...source,rect:{x:520,y:200,width:160,height:96}}
  assert.deepEqual(adjacentPlacements(source,[source,neighbor]),positions.slice(1))
  const bottom={...source,rect:{x:2**40,y:760,width:480,height:320}}
  assert.deepEqual(adjacentPlacements(bottom,[bottom]),[])
})

test('first Focus fits on reveal from a distant origin or cropped zoom',()=>{
  const rect={x:0,y:0,width:480,height:320}
  for(const [width,height,scale] of [[690,480,1],[690,480,1.75],[870,560,2]]){
    const old={x:2**35,y:170,height,zoom:scale}
    const {pose}=revealFocusView(old,width,rect)
    assert.equal(pose.x,0);assert.equal(pose.y,0)
    assert.ok(pose.zoom<=scale)
    assert.ok(rect.width*pose.zoom<=width && rect.height*pose.zoom<=height)
    if(rect.width*scale<=width && rect.height*scale<=height)assert.equal(pose.zoom,scale)
    assert.equal(old.x,2**35)
  }
})

test('placement outlines pass pointer input through to the pan surface except on the central control',()=>{
  const component=readFileSync(new URL('../src/FocusPlacement.svelte',import.meta.url),'utf8')
  assert.match(component,/\.guide\s*\{[^}]*pointer-events:none/)
  assert.match(component,/\.guide button\s*\{[^}]*pointer-events:auto/)
  assert.doesNotMatch(component,/<div[^>]*(?:onpointer|onclick)/)
})

test('Text edits commit only the changed literal body, original identities and reviewed content revision',()=>{
  const {focus,elements}=focusFixture.afterText
  const start=textDraft(focus.id,elements[0])
  assert.equal(textCommand(start),undefined)
  for(const body of ['', '🟣'.repeat(4096), '</textarea> /']){
    assert.deepEqual(textCommand({...start,body}),{focusId:focus.id,elementId:elements[0].id,contentRevision:elements[0].contentRevision,body})
  }
  for(const body of ['🟣'.repeat(4096)+'a','\ud800'])assert.equal(textCommand({...start,body}),undefined)
})

test('same-identity refresh preserves dirty text and a newer saved version requires explicit review',()=>{
  const {detail,afterText}=focusFixture
  const draft={...textDraft(detail.focus.id,detail.elements[0]),body:'session draft'}
  assert.equal(reconcileText(draft,detail),draft)
  const conflict=reconcileText(draft,afterText)
  assert.equal(conflict.body,draft.body)
  assert.equal(conflict.conflict.body,afterText.elements[0].body)
  assert.equal(textCommand(conflict),undefined)
  assert.equal(reconcileText(conflict,detail),conflict)
  const retried=reviewText(conflict,true)
  assert.deepEqual(textCommand(retried),{focusId:draft.focusId,elementId:draft.elementId,contentRevision:2,body:'session draft'})
  const acknowledged={...afterText,elements:[{...afterText.elements[0],contentRevision:3,body:'session draft'}]}
  assert.equal(textCommand(reconcileText(retried,acknowledged)),undefined)
  const adopted=reviewText(conflict,false)
  assert.equal(adopted.body,afterText.elements[0].body)
  assert.equal(textCommand(adopted),undefined)
})

test('missing or replaced editor identities leave text recoverable and block writes',()=>{
  const detail=focusFixture.detail
  const draft={...textDraft(detail.focus.id,detail.elements[0]),body:'copy me'}
  for(const changed of [undefined,{...detail,elements:[]},{...detail,focus:{...detail.focus,id:'replacement'}},
    {...detail,elements:[{...detail.elements[0],id:'replacement'}]}]){
    const missing=reconcileText(draft,changed)
    assert.equal(missing.body,'copy me')
    assert.equal(missing.missing,true)
    assert.equal(textCommand(missing),undefined)
    assert.deepEqual(reconcileText(missing,detail),draft)
  }
})

test('Editor XY bounds enclose off-crop Elements without changing their geometry',()=>{
  const elements=[{rect:{x:-240,y:180,width:160,height:96}},{rect:{x:820,y:-80,width:320,height:128}}]
  const original=structuredClone(elements)
  assert.deepEqual(editorBounds(elements),{left:-264,top:-104,width:1428,height:404})
  assert.deepEqual(elements,original)
})


test('right and below placement submit the displayed logical origin through the strict typed create adapter',async t=>{
  const f=focusFixture
  const source={...f.detail.focus,rect:{x:2**34+10,y:20,width:480,height:320}}
  const previous=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=>'synthetic'}})
  t.after(()=>{if(previous)Object.defineProperty(globalThis,'sessionStorage',previous);else delete globalThis.sessionStorage})
  const sent=[]
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    assert.equal(path,'/api/v1/focus/create')
    assert.equal(init.method,'POST')
    const body=JSON.parse(init.body)
    sent.push(body)
    assert.deepEqual(Object.keys(body).sort(),[...Object.keys(f.scope),'requestId','compositionRevision','body','x','y','initialType'].sort())
    return Response.json({...f.receipt,requestId:body.requestId})
  })
  const positions=adjacentPlacements(source,[source])
  assert.deepEqual(positions.map(point=>point.side),['right','below'])
  for(const [index,point] of positions.entries()){
    const requestId=crypto.randomUUID(),revision=4+index
    const attempt=createFocusAttempt(requestId,revision,'',point,'empty')
    assert.equal((await attempt.submit(focusV1,f.scope)).requestId,requestId)
    const {x,y}=source.rect
    assert.deepEqual(sent[index],{...f.scope,requestId,compositionRevision:revision,initialType:'empty',body:'',
      x:index===0 ? x+480+24 : x,y:index===0 ? y : y+320+24})
  }
})

test('Build is local to one opening and a pending or failed draft decision cannot enter View',async()=>{
  const {ProjectMode}=await projectComponents()
  const mode=new ProjectMode()
  assert.equal(mode.current,'build')
  let resolve
  const waiting=mode.change('view',()=>new Promise(done=>{resolve=done}))
  assert.equal(mode.pending,true)
  assert.equal(mode.current,'build')
  assert.equal(await mode.change('view',()=>assert.fail('duplicate departure')),false)
  resolve(false)
  assert.equal(await waiting,false)
  assert.equal(mode.current,'build')
  assert.equal(mode.pending,false)
  assert.equal(await mode.change('view',async()=>true),true)
  assert.equal(mode.current,'view')
  assert.equal(await mode.change('view',()=>assert.fail('duplicate mode')),false)
  assert.equal(new ProjectMode().current,'build')
  assert.equal(await mode.change('build',async()=>true),true)
  assert.equal(mode.current,'build')
})

test('View renders only the header controls and full-size selectable canvas',async t=>{
  const rendered=await projectComponents()
  t.mock.getter(rendered.ProjectMode.prototype,'current',()=> 'view')
  const view=rendered.environment()
  assert.match(view,/aria-label="Project mode"/)
  assert.match(view,/Workspace 1 canvas/)
  assert.match(view,/class="project-canvas[^"]*viewing/)
  assert.match(view,/class="canvas-shell[^"]*viewing/)
  assert.doesNotMatch(view,/<nav|<aside|data-menu=|>Tasks<|>Elements<|project-view-controls|data-role="genesis"|Reload Focuses/)
  const projectCSS=readFileSync(new URL('../src/ProjectEnvironment.svelte',import.meta.url),'utf8')
  const canvasCSS=readFileSync(new URL('../src/WorkspaceCanvas.svelte',import.meta.url),'utf8')
  assert.match(projectCSS,/\.project-canvas\.viewing\s*\{grid-template-columns:minmax\(0,1fr\);grid-template-rows:minmax\(0,1fr\)\}/)
  assert.match(canvasCSS,/\.canvas-shell\.viewing\s*\{grid-area:1\/1\}/)
  const card=rendered.card(focusFixture.detail,false)
  assert.match(card,/data-focus="[^"]+"[^>]*aria-pressed="true"/)
  assert.match(card,/>Draft</)
  assert.doesNotMatch(card,/data-handle=|data-focus-actions=|disabled|Create Focus|Edit Focus/)
})

test('a taller View fits legally and restores the Build camera unless View navigation supersedes it',async()=>{
  const {ModeViewport,restored}=await import('../src/viewport.ts')
  const camera=new ModeViewport()
  for(const start of [{x:2**35,y:0,height:540,zoom:.5},{x:2**35,y:540,height:540,zoom:1}]){
    const view=camera.fit(start,588,false)
    assert.equal(camera.temporary,true)
    assert.equal(view.x,start.x)
    assert.ok(view.y+view.height/view.zoom<=1080)
    const resized=camera.fit(view,600,false)
    assert.deepEqual(camera.fit(resized,540,true),start)
    assert.equal(camera.temporary,false)
    const moved={...camera.fit(start,588,false),x:42}
    camera.navigated()
    assert.equal(camera.temporary,false)
    assert.deepEqual(camera.fit(moved,540,true),restored(moved,540))
    camera.fit(start,588,false)
    const fresh={...start,x:start.x+128}
    const updated=camera.fit(fresh,588,false,true)
    assert.equal(camera.temporary,true)
    assert.deepEqual(camera.fit(updated,540,true),fresh)
  }
})


test('expanded fit contains the ordered internal rectangles and preserves both cameras through an Editor save',async()=>{
  const {fitComposition,zoomComposition,constrainCamera,compositionBounds}=await import('../src/expanded-camera.ts')
  const {expanded,editor,card,ExpandedSession}=await projectComponents()
  const source=focusFixture.detail, first=source.elements[0]
  const detail={...source,focus:{...source.focus,rect:{x:2**35,y:120,width:160,height:96},elementCount:2},elements:[
    {...first,rect:{x:410,y:291,width:240,height:116},body:'First <literal>'},
    {...first,id:'second',order:1,rect:{x:-820,y:-370,width:480,height:320},body:'Second'}
  ]}
  const snapshot=structuredClone(detail),workspace={x:2**35,y:120,height:500,zoom:1.5}
  const box=compositionBounds(detail.elements)
  assert.deepEqual(box,{x:-820,y:-370,width:1470,height:777})
  for(const size of [{width:840,height:440},{width:1000,height:510},{width:1450,height:780}]){
    const fit=fitComposition(box,size)
    for(const {rect:r} of detail.elements){
      assert.ok((r.x-fit.x)*fit.scale>=0 && (r.y-fit.y)*fit.scale>=0)
      assert.ok((r.x+r.width-fit.x)*fit.scale<=size.width && (r.y+r.height-fit.y)*fit.scale<=size.height)
    }
    const zoom=zoomComposition(fit,box,size,4,size.width/2,size.height/2)
    assert.ok(zoom.scale>fit.scale)
    const pan=constrainCamera({...zoom,x:zoom.x+50,y:zoom.y+20},box,size)
    assert.notDeepEqual(pan,zoom)
    const before=structuredClone(pan)
    const view=new ExpandedSession(detail)
    const edited={...detail,focus:{...detail.focus,revision:2},elements:[{...detail.elements[0],body:'',contentRevision:2},detail.elements[1]]}
    view.accept(edited)
    assert.equal(view.detail.focus.id,detail.focus.id)
    assert.equal(view.detail.elements[0].body,'')
    assert.deepEqual(view.detail.focus.rect,snapshot.focus.rect)
    assert.deepEqual(view.detail.elements.map(row=>row.rect),snapshot.elements.map(row=>row.rect))
    assert.deepEqual(constrainCamera(pan,compositionBounds(view.detail.elements),size),before)
  }
  assert.deepEqual(workspace,{x:2**35,y:120,height:500,zoom:1.5})
  assert.deepEqual(detail,snapshot)
  const rendered=expanded(detail)
  assert.match(rendered,/data-role="expanded-collapse"/)
  assert.match(rendered,/First &lt;literal>[\s\S]*data-element="second"[\s\S]*Second/)
  assert.match(rendered,/data-role="expanded-port"/)
  assert.doesNotMatch(rendered,/<textarea|data-handle=|data-focus-actions=/)
  assert.match(expanded(detail,'ready',true),/<section[^>]*inert/)
  assert.match(editor(detail,focusFixture.scope,true),/‹ Expanded Focus/)
  assert.match(card(detail,false),/aria-keyshortcuts="Enter"/)
  assert.doesNotMatch(card(detail,true),/aria-keyshortcuts=/)
})

test('expanded reads use only the pinned detail endpoint and distinguish absence, conflicts, and unavailable reads',async t=>{
  const {ExpandedSession,expandedAdapter,expanded}=await projectComponents()
  const f=focusFixture,viewer=new ExpandedSession(f.detail),calls=[]
  const prior=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=> 'synthetic'}})
  t.after(()=>{if(prior)Object.defineProperty(globalThis,'sessionStorage',prior);else delete globalThis.sessionStorage})
  let response
  t.mock.method(globalThis,'fetch',async(url,init)=>{
    calls.push(url)
    assert.deepEqual(JSON.parse(init.body),{...f.scope,focusId:f.detail.focus.id})
    return response
  })
  for(const [code,data,expected] of [[200,f.detail,'ready'],[500,{error:'storage_unavailable'},'unavailable'],
      [409,{error:'environment_conflict'},'unavailable'],[200,f.afterText,'ready'],[404,{error:'focus_not_found'},'gone']]){
    response=Response.json(data,{status:code})
    await viewer.read(expandedAdapter,f.scope,()=>true,()=>assert.fail('unexpected expired session'))
    assert.equal(viewer.status,expected)
    if(expected==='unavailable'){
      const body=expanded(viewer.detail,expected)
      assert.match(body,/last loaded composition/)
      assert.match(body,/data-role="expanded-retry"/)
    }
  }
  assert.deepEqual(calls,Array(5).fill('/api/v1/focus/detail'))
  assert.equal(viewer.detail.focus.id,f.detail.focus.id)
})

test('late detail responses cannot reopen, replace or roll back an expanded Focus',async()=>{
  const {ExpandedSession,ExpandedReadError}=await projectComponents()
  const {scope,detail,afterText}=focusFixture
  let done,fail,current=true
  const api={detail:()=>new Promise((resolve,reject)=>{done=resolve;fail=reject})}
  const viewer=new ExpandedSession(detail)
  const read=()=>viewer.read(api,scope,()=>current,()=>assert.fail('late expiration'))
  const a=read()
  viewer.accept(afterText)
  fail(new ExpandedReadError(404,'focus_not_found'))
  await a
  assert.equal(viewer.status,'ready')
  assert.equal(viewer.detail.focus.revision,afterText.focus.revision)
  const b=read()
  done({...detail,focus:{...detail.focus,id:'other',name:detail.focus.name}})
  await b
  assert.equal(viewer.status,'unavailable')
  assert.equal(viewer.detail.focus.id,detail.focus.id)
  const c=read()
  current=false
  fail(new ExpandedReadError(401,'session_required'))
  await c
  assert.equal(viewer.detail.focus.revision,afterText.focus.revision)
})

test('Element Tasks expand flat group selection without changing individual targets or external geometry',async()=>{
  const {selectedElements,taskAllowed,gestureOperation,previewElement}=await import('../src/element-geometry.ts')
  const base=focusFixture.detail.elements[0]
  const rows=['first','middle','last'].map((id,i)=>({...base,id,rect:{...base.rect,x:i*20},groupId:i!==1?'group-a':''}))
  const before=structuredClone(rows)
  assert.deepEqual(selectedElements(rows,['last','first']).map(e=>e.id),['first','last'])
  for(const task of ['rotate','resize','group','align'])assert.equal(taskAllowed(task,rows,['last']),false)
  for(const task of ['move','layer','duplicate','ungroup','lock','delete'])assert.equal(taskAllowed(task,rows,['last']),true)
  assert.equal(taskAllowed('delete',rows,['first','middle']),true)
  assert.equal(taskAllowed('align',rows,['middle','last']),true)
  assert.equal(taskAllowed('group',rows,['middle','last']),true)
  assert.equal(taskAllowed('rotate',rows.map(e=>({...e,groupId:''})),['first','last']),false)
  const locked=rows.map(row=>({...row,locked:row.id==='first'}))
  assert.equal(taskAllowed('unlock',locked,['last']),true)
  for(const task of ['move','layer','duplicate','delete','ungroup','align','lock'])assert.equal(taskAllowed(task,locked,['last']),false)
  const op=gestureOperation('move',rows[2],['last'],{x:220,y:150},{x:187.2,y:225.4})
  assert.deepEqual(op,{action:'move',ids:['last'],dx:-33,dy:75})
  const preview=rows.map(row=>previewElement(row,['first','last'],op))
  assert.equal(preview[1],rows[1])
  assert.deepEqual(preview.map(e=>e.rect.x),[-33,20,7])
  assert.deepEqual(preview.map(e=>e.rect.width),rows.map(e=>e.rect.width))
  assert.deepEqual(rows,before)
  assert.equal(gestureOperation('move',rows[2],['last'],{x:1,y:1},{x:1,y:1}),undefined)
})

test('Element resizing keeps the rotated opposite corner anchored and expansion fits its four corners',async()=>{
  const {gestureOperation,rotatedBounds}=await import('../src/element-geometry.ts')
  const {compositionBounds}=await import('../src/expanded-camera.ts')
  const {elements}=focusFixture.detail
  function corners(r,rotation){
    const a=rotation*Math.PI/180,c=Math.cos(a),s=Math.sin(a)
    return [[-1,-1],[-1,1],[1,-1],[1,1]].map(([x,y])=>({
      x:r.x+r.width/2+x*r.width*c/2-y*r.height*s/2,
      y:r.y+r.height/2+x*r.width*s/2+y*r.height*c/2
    }))
  }
  for(const rotation of [0,30,90,135,180,270,343]){
    const row={...elements[0],rotation,rect:{x:-130,y:250,width:70,height:135}}
    const op=gestureOperation('resize',row,[row.id],{x:120,y:140},{x:145,y:200})
    assert.equal(op.action,'resize')
    assert.ok(op.rect.width>0 && op.rect.height>0)
    const old=corners(row.rect,rotation)[0],next=corners(op.rect,rotation)[0]
    assert.ok(Math.abs(old.x-next.x)<=.5+1e-8 && Math.abs(old.y-next.y)<=.5+1e-8)
    const union=compositionBounds([row])
    const bounds=rotatedBounds(row.rect,rotation)
    for(const key of ['x','y','width','height'])assert.ok(Math.abs(union[key]-bounds[key])<1e-8)
    for(const p of corners(row.rect,rotation)){
      assert.ok(p.x>=union.x-1e-8 && p.x<=union.x+union.width+1e-8)
      assert.ok(p.y>=union.y-1e-8 && p.y<=union.y+union.height+1e-8)
    }
    const cx=row.rect.x+row.rect.width/2,cy=row.rect.y+row.rect.height/2
    assert.deepEqual(gestureOperation('rotate',row,[row.id],{x:cx+25,y:cy},{x:cx,y:cy+25}),{action:'rotate',ids:[row.id],degrees:90})
  }
})

test('WB-08 span editing keeps UTF-16 positions, style intersections and references across replacements',async()=>{
  const {formatRange,replaceSpans,editRange,paragraphRange}=await import('../src/text-format.ts')
  const body='😀AA\uFFFCZ'
  const spans=[{start:0,end:4,bold:true},{start:4,end:5,reference:'source'},{start:5,end:6,italic:true}]
  const styled=formatRange(spans,{start:2,end:6},{underline:true})
  assert.deepEqual(styled,[
    {start:0,end:2,bold:true},{start:2,end:4,bold:true,underline:true},
    {start:4,end:5,reference:'source',underline:true},{start:5,end:6,italic:true,underline:true}
  ])
  assert.deepEqual(formatRange(styled,{start:2,end:6},{underline:undefined}),spans)
  const erased=editRange(body,'😀A\uFFFCZ',{start:3,end:3},2)
  assert.deepEqual(erased,{start:2,end:3,length:0})
  assert.deepEqual(replaceSpans(spans,erased,0),[{start:0,end:3,bold:true},{start:3,end:4,reference:'source'},{start:4,end:5,italic:true}])
  const inserted=replaceSpans(spans,{start:4,end:5},2)
  assert.equal(inserted.some(s=>s.reference),false)
  assert.deepEqual(editRange('😀','😁'),{start:0,end:2,length:2})
  assert.deepEqual(paragraphRange('one\ntwo\nthree',{start:4,end:8}),{start:4,end:7})
  assert.deepEqual(replaceSpans([],{start:0,end:0},1,{reference:'id'}),[{start:0,end:1,reference:'id'}])
  assert.deepEqual(replaceSpans([{start:0,end:1,reference:'id'}],{start:1,end:1},1,{reference:'id'}),
    [{start:0,end:1,reference:'id'},{start:1,end:2,reference:'id'}])
})

test('format-only drafts survive geometry refreshes and need explicit review after conflicting format saves',()=>{
  const {detail}=focusFixture,element={...detail.elements[0],body:'body'}
  const draft={...textDraft(detail.focus.id,element),spans:[{start:0,end:4,bold:true}]}
  assert.deepEqual(textCommand(draft).spans,draft.spans)
  const changed={...detail,elements:[{...element,rotation:90,locked:true}]}
  assert.equal(reconcileText(draft,changed),draft)
  const remote={...element,contentRevision:element.contentRevision+1,spans:[{start:0,end:4,color:'#ff0000'}]}
  const conflict=reconcileText(draft,{...detail,elements:[remote]})
  assert.deepEqual(conflict.conflict.spans,remote.spans)
  assert.equal(textCommand(conflict),undefined)
  assert.deepEqual(textCommand(reviewText(conflict,true)),{focusId:draft.focusId,elementId:draft.elementId,
    contentRevision:remote.contentRevision,body:'body',spans:draft.spans})
  assert.equal(textCommand(reviewText(conflict,false)),undefined)
  const cleared={...textDraft(detail.focus.id,remote),spans:[]}
  assert.deepEqual(textCommand(cleared).spans,[])
})

test('formatted and referenced Text renders as literal content across the three presentations',async()=>{
  const {card,editor,expanded}=await projectComponents()
  const d=focusFixture.detail
  const body='😀\uFFFC\n\uFFFC\n\uFFFC\n\uFFFC\n\uFFFC'
  const spans=[{start:0,end:2,heading:2,bold:true,underline:true,italic:true,align:'right',size:32,color:'#907050'},
    ...['entity','attribute','file','deleted','unavailable'].map((reference,i)=>({start:2+i*2,end:3+i*2,reference,list:i<2?'number':'bullet'}))]
  const found=[
    {id:'entity',status:'available',source:{kind:'entity',name:'Name',alias:'Live <alias>'}},
    {id:'attribute',status:'available',source:{kind:'attribute',name:'Count',value:'73'}},
    {id:'file',status:'available',source:{kind:'file',name:'Budget.txt'}},
    {id:'deleted',status:'missing'},{id:'unavailable',status:'unavailable'}]
  const detail={...d,elements:[{...d.elements[0],body,spans,rotation:35}]}
  for(const html of [card(detail,true,found),expanded(detail,'ready',false,found),editor(detail,focusFixture.scope,false,found)]){
    for(const label of ['Live &lt;alias>','73','Budget.txt','Missing reference','Unavailable reference','rotate(35deg)','32px','#907050','text-align: right','font-style: italic','text-decoration: underline'])assert.ok(html.includes(label),label)
    assert.doesNotMatch(html,/<alias>/)
    assert.match(html,/1\. .*Live &lt;alias>/s)
    assert.match(html,/2\. .*73/s)
  }
  const html=editor(detail,focusFixture.scope,false,found)
  for(const task of ['Move','Resize','Rotate','Group','Ungroup','Lock','Unlock','Duplicate','Layer','Delete','Align'])assert.ok(html.includes('>'+task+'</option>'))
  assert.match(html,/Choose Workbench for placement/);assert.match(html,/Place by coordinates/);assert.match(html,/Insert reference/)
})

test('source refresh filters picker kinds, distinguishes missing and unavailable, and drops late profiles',async()=>{
  const {SourceCatalog}=await projectComponents()
  let label='First alias',status='available',fail=false
  const source=(id,kind)=>({id,kind,name:id,alias:label,revision:1})
  const catalog=new SourceCatalog(()=>assert.fail('unexpected session expiry'),
    async()=>['domain','entity','attribute','schema','file'].map(type=>source(type,type)),
    async ids=>{
      if(fail)throw Error('offline read failed')
      return ids.map(id=>({id,status,source:status==='available'?source(id,'entity'):undefined}))
    })
  catalog.observe(['entity','entity'])
  await catalog.refresh()
  await new Promise(resolve=>queueMicrotask(resolve))
  assert.deepEqual(catalog.choices().map(r=>r.kind),['entity','attribute','file'])
  label='Renamed'
  await catalog.refresh()
  assert.equal(catalog.resolved()[0].source.alias,'Renamed')
  status='missing';await catalog.refresh()
  assert.equal(catalog.resolved()[0].status,'missing')
  fail=true;await catalog.refresh()
  assert.equal(catalog.resolved()[0].status,'unavailable')
  let release
  const late=new SourceCatalog(()=>{},()=>new Promise(resolve=>{release=resolve}),async()=>[])
  const pending=late.refresh()
  late.clear()
  release([source('private','entity')])
  await pending
  assert.deepEqual(late.choices(),[])
  assert.deepEqual(late.resolved(),[])
})

test('a placement click needs no movement, drags and cancelled presses cannot create an Element',async()=>{
  const {placementAction}=await import('../src/element-geometry.ts')
  const press={pointerId:7,clientX:266,clientY:132}
  const event=(type,overrides={})=>({...press,type,...overrides})
  assert.equal(placementAction(press,event('pointerup')),'place')
  assert.equal(placementAction(press,event('pointerup',{clientX:268})),'place')
  assert.equal(placementAction(press,event('pointermove',{clientY:137})),'drag')
  assert.equal(placementAction(press,event('pointerup',{clientY:137})),'drag')
  assert.equal(placementAction(press,event('lostpointercapture')),'cancel')
  assert.equal(placementAction(press,event('pointercancel')),'cancel')
  assert.equal(placementAction(press,event('pointerup',{pointerId:12})),'ignore')
  assert.equal(placementAction(undefined,event('pointerup')),'ignore')
})

test('a long Elements list has its own scrolling area, separate from Tasks and the Text field',async()=>{
  const {editor}=await projectComponents()
  const base=focusFixture.detail
  const elements=Array.from({length:256},(_,i)=>({...base.elements[0],id:'text-'+i,order:i,body:'Entry '+i}))
  const html=editor({...base,elements},focusFixture.scope)
  const section=id=>html.match(new RegExp('<section[^>]*aria-labelledby="'+id+'"[^>]*>(.*?)</section>','s'))?.[1]
  const tasks=section('editor-tasks'),entries=section('editor-elements')
  assert.match(tasks,/>Task <select/)
  assert.doesNotMatch(tasks,/Add Element|Place Text|Text 256/)
  assert.match(entries,/Add Element[\s\S]*Choose Workbench for placement[\s\S]*Place by coordinates[\s\S]*aria-label="Element selection"[\s\S]*Select Text 256 for Tasks/)
  assert.doesNotMatch(entries,/>Task <select/)
  assert.match(html,/<\/aside>[\s\S]*aria-label="Element composition"[\s\S]*<textarea[^>]*aria-label="Text body"/)
  const css=readFileSync(new URL('../src/FocusEditor.svelte',import.meta.url),'utf8')
  assert.match(css,/\.editor-rail \{[^}]*grid-template-rows:repeat\(2,minmax\(0,1fr\)\);min-height:0/)
  assert.match(css,/\.rail-panel \{[^}]*grid-template-rows:auto minmax\(0,1fr\)/)
  assert.match(css,/\.rail-scroll \{overflow:auto;min-height:0/)
  function clamp(selector,property){
    const rule=css.split(selector+' {')[1].split('}')[0]
    const match=rule.match(new RegExp(property+':clamp\\((\\d+)rem,(\\d+)vh,(\\d+)rem\\)'))
    assert.ok(match)
    return height=>Math.max(16*Number(match[1]),Math.min(height*Number(match[2])/100,16*Number(match[3])))
  }
  const list=clamp('.element-list','max-height')
  assert.match(css,/\.in-box \{display:grid;height:100%/)
  assert.match(css,/\.element-box:focus-within \{z-index:1/)
  assert.match(entries,/Larger Text field/)
  for(const [width,height,zoom,listPx] of [[1024,600,1,96,72],[1280,800,1.25,102.4,76.8],[1920,1080,1,160,128]]){
    assert.equal(list(height/zoom),listPx,width+'px list cap')
  }
})

test('a pending Text save publishes its acknowledgement and honors the input owner at completion',async()=>{
  const {finishEditorSave,captureCaret,restoreCaret}=await import('../src/focus-text.ts')
  const {detail}=focusFixture,element=detail.elements[0]
  for(const prompting of [false,true]){
    let draft={...textDraft(detail.focus.id,element),body:'Awaiting acknowledgement'}
    const actions=[]
    const field={dataset:{role:'edit-text-'+element.id},selectionStart:2,selectionEnd:9,selectionDirection:'backward',
      setSelectionRange:(...args)=>actions.push(args)}
    const state={live:true,overlay:false,prompting,finish:true,answer:ok=>actions.push(ok),close:()=>actions.push('close'),focusBody:()=>actions.push('focus')}
    let acknowledge
    const pending=new Promise(resolve=>{acknowledge=resolve}).then(saved=>{
      draft=reconcileText(draft,saved)
      return !textCommand(draft)
    })
    const submission=finishEditorSave(pending,()=>({...state}))
    const range=captureCaret(field)
    state.overlay=true
    acknowledge({...detail,elements:[{...element,body:draft.body,contentRevision:element.contentRevision+1}]})
    await submission
    assert.deepEqual(actions,prompting?[false]:[])
    assert.equal(draft.saved,'Awaiting acknowledgement')
    assert.equal(draft.elementId,element.id)
    state.overlay=false
    restoreCaret(range,{...field,dataset:{role:'edit-text-other'}})
    assert.deepEqual(actions,prompting?[false]:[])
    restoreCaret(range,field)
    assert.deepEqual(actions.at(-1),[2,9,'backward'])
    await finishEditorSave(Promise.resolve(true),()=>({...state}))
    assert.equal(actions.at(-1),prompting?true:'close')
  }
})

test('file picker distinguishes equal filenames by managed folder ancestry and retains file IDs after a move',async()=>{
  const {referencePicker,SourceCatalog}=await projectComponents()
  const {referenceText}=await import('../src/text-format.ts')
  const folder=(id,name,parentId='')=>({id,kind:'folder',name,parentId,revision:1})
  const file=(id,parentId)=>({id,kind:'file',name:'report.pdf',parentId,revision:1})
  const draft=file('draft-file','draft-reports'),final=file('final-file','final-reports'),root=file('root-file','')
  const folders=[folder('drafts','Drafts'),folder('draft-reports','Reports','drafts'),
    folder('final','Final'),folder('final-reports','Reports','final')]
  let rows=[draft,final,root,...folders]
  const catalog=new SourceCatalog(()=>assert.fail('unexpected expiry'),async()=>rows,async()=>[])
  await catalog.refresh()
  const html=referencePicker(catalog)
  assert.match(html,/<option value="draft-file">File · Drafts \/ Reports \/ report\.pdf<\/option>/)
  assert.match(html,/<option value="final-file">File · Final \/ Reports \/ report\.pdf<\/option>/)
  assert.match(html,/<option value="root-file">File · report\.pdf<\/option>/)
  assert.deepEqual(catalog.choices().map(s=>s.id),[draft.id,final.id,root.id])
  for(const folder of folders)assert.ok(!html.includes('value="'+folder.id+'"'))
  rows=rows.map(s=>s.id===draft.id ? {...s,parentId:'drafts',revision:2} : s)
  await catalog.refresh()
  assert.match(referencePicker(catalog),/<option value="draft-file">File · Drafts \/ report\.pdf<\/option>/)
  assert.equal(referenceText({id:draft.id,status:'available',source:rows[0]}),'report.pdf')
})

function mixedDetail(){
  const d=focusFixture.detail,text=d.elements[0]
  const empty={title:'',completed:false,date:'',notify:false,references:[],items:[]}
  const milestone={...text,id:'checkpoint',type:'wb07.milestone',order:1,groupId:'mixed',rotation:45,
    work:{...empty,title:'Review <copy>',completed:true,date:'2027-01-02',notify:true,references:['entity']}}
  const list={...text,id:'list',type:'wb09.list',order:2,
    work:{...empty,title:'Materials',items:[
      {id:'one',title:'Paper',completed:false,date:'',time:'',recurrence:'',references:[]},
      {id:'two',title:'Return <binder>',completed:true,date:'2027-01-03',time:'16:30',recurrence:'weekly',references:['file']}
    ]}}
  return {...d,focus:{...d.focus,elementCount:3},elements:[{...text,groupId:'mixed'},milestone,list]}
}

test('three presentations retain mixed Element order, live references, selected list occurrence and literal titles',async()=>{
  const {card,expanded,editor}=await projectComponents()
  const d=mixedDetail(),found=[
    {id:'entity',status:'available',source:{id:'entity',name:'Owner',alias:'Archivist',kind:'entity'}},
    {id:'file',status:'available',source:{id:'file',name:'Receipt.pdf',kind:'file'}}]
  const sheet=editor(d,focusFixture.scope,true,found,'list','two')
  for(const html of [card(d,true,found),expanded(d,'ready',false,found,'list','two'),sheet]){
    assert.match(html,/Review &lt;copy>[\s\S]*Materials[\s\S]*Paper[\s\S]*Return &lt;binder>/)
    assert.match(html,/Archivist/);assert.match(html,/Receipt\.pdf/);assert.doesNotMatch(html,/<binder>|<copy>/)
  }
  assert.match(sheet,/aria-label="Editor actions"/)
  assert.match(sheet,/aria-label="Select Milestone · Review &lt;copy> for Tasks"|Select Milestone · Review <copy> for Tasks/)
  assert.match(sheet,/data-role="item-title-list-two"/);assert.match(sheet,/Move item up/);assert.match(sheet,/Remove item…/)
  assert.doesNotMatch(sheet,/aria-label="Text body"|Text formatting/)
  const milestone=editor(d,focusFixture.scope,false,found,'checkpoint')
  assert.match(milestone,/Notify on target date/);assert.match(milestone,/aria-label="Editor actions"/)
  const milestoneFields=milestone.slice(milestone.indexOf('<legend>Milestone</legend>'))
  assert.doesNotMatch(milestoneFields,/option value="file"/)
  const view=expanded(d,'ready',false,found,'list','two')
  assert.match(view,/data-work-item="two" aria-current="true"/)
  assert.doesNotMatch(view,/type="checkbox"|Item title/)
  assert.match(expanded(d,'ready',false,found,'list','gone'),/Unavailable item/)
  assert.match(expanded(d,'ready',false,found,'gone',''),/Unavailable Element/)
  const {selectedElements,taskAllowed}=await import('../src/element-geometry.ts')
  assert.deepEqual(selectedElements(d.elements,['checkpoint']).map(e=>e.id),[d.elements[0].id,'checkpoint'])
  assert.equal(taskAllowed('rotate',d.elements,['checkpoint']),false)
  assert.equal(taskAllowed('delete',d.elements,['checkpoint']),true)
})

test('work drafts retain edits on refresh, require fresh deletion review and recover assigned item IDs after a lost save',async()=>{
  const {editorDraft,editorDirty,reviewEditor,reconcileEditor,validWork,confirmedWork,newItem}=await import('../src/work-draft.ts')
  const d=mixedDetail(),row=d.elements[2]
  const draft=editorDraft(d.focus.id,row)
  draft.work.title='New list title'
  draft.work.items.splice(0,1)
  draft.work.items.push({...newItem(),title:'Unsaved'})
  assert.equal(editorDirty(draft),true);assert.equal(validWork(draft),true)
  assert.equal(reconcileEditor(draft,d),draft)
  assert.deepEqual(row.work.items.map(i=>i.id),['one','two'])
  assert.equal(reconcileEditor(draft,{...d,elements:[d.elements[0]]}).missing,true)
  const remote={...row,contentRevision:row.contentRevision+1,work:{...row.work,title:'Remote',
    items:[...row.work.items,{...newItem(),id:'added',title:'Other writer'}]}}
  const conflict=reconcileEditor(draft,{...d,elements:[remote]})
  assert.equal(conflict.conflict.revision,remote.contentRevision)
  const restored=reviewEditor(conflict,true)
  assert.equal(restored.work.title,'New list title')
  assert.deepEqual(restored.work.items.map(i=>i.id),['two','','one','added'])
  assert.equal(restored.revision,remote.contentRevision)
  assert.equal(editorDirty(reviewEditor(conflict,false)),false)
  const saved={...row,contentRevision:row.contentRevision+1,work:{...draft.work,items:[
    draft.work.items[0],{...draft.work.items[1],id:'assigned'}]}}
  assert.equal(confirmedWork(draft,saved),true)
  assert.equal(confirmedWork(draft,{...saved,id:'another'}),false)
  assert.equal(confirmedWork(draft,{...saved,work:{...saved.work,title:'Foreign edit'}}),false)
  const missing=reviewEditor({...draft,conflict:{work:{...row.work,items:[]},revision:2}},true)
  assert.equal(validWork(missing),false)
  const milestone=editorDraft(d.focus.id,d.elements[1]);milestone.work.date=''
  assert.equal(validWork(milestone),false);milestone.work.notify=false;assert.equal(validWork(milestone),true)
})

test('notification controls and full Work saves use current revisions and stable item IDs',async t=>{
  const {saveWorkContent,readNotificationPolicy,saveNotificationPolicy}=await import('../src/api.ts')
  const d=mixedDetail(),scope=focusFixture.scope,element=d.elements[2],calls=[]
  const previous=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=> 'synthetic'}})
  t.after(()=>{if(previous)Object.defineProperty(globalThis,'sessionStorage',previous);else delete globalThis.sessionStorage})
  t.mock.method(globalThis,'fetch',async(path,init)=>{
    calls.push({path,method:init.method,body:JSON.parse(init.body)})
    return Response.json(path.endsWith('/work')?d:{projectEnabled:true,focusOverride:null,revision:5})
  })
  const project=await readNotificationPolicy(scope,'')
  await saveNotificationPolicy(scope,'',project.revision,'project',false)
  const focus=await readNotificationPolicy(scope,d.focus.id)
  await saveNotificationPolicy(scope,d.focus.id,focus.revision,'focus',null)
  const work={...element.work,items:[element.work.items[1],element.work.items[0],{...element.work.items[0],id:''}]}
  await saveWorkContent(scope,d.focus.id,element.id,element.contentRevision,work)
  assert.deepEqual(calls.map(c=>c.method),['POST','PUT','POST','PUT','POST'])
  assert.deepEqual(calls[1].body,{...scope,focusId:'',revision:5,level:'project',enabled:false})
  assert.deepEqual(calls[3].body,{...scope,focusId:d.focus.id,revision:5,level:'focus',enabled:null})
  assert.deepEqual(calls[4],{method:'POST',path:'/api/v1/focus/work',body:{...scope,focusId:d.focus.id,elementId:element.id,contentRevision:element.contentRevision,work}})
})

test('plain, mixed and empty checklists omit only pristine new rows at Apply and receipt recovery',async()=>{
  const {editorDraft,editorDirty,workIssue,submittedWork,newItem,confirmedWork,reviewEditor}=await import('../src/work-draft.ts')
  const {focus,elements}=mixedDetail()
  const d=editorDraft(focus.id,elements[2])
  const old=d.work.items[0]
  const first={...newItem(),title:'Unscheduled'}
  const scheduled={...newItem(),title:'Scheduled',date:'2028-02-29',time:'09:30',recurrence:'weekly'}
  d.work.items=[newItem(),old,first,newItem(),scheduled]
  const data=submittedWork(d.work)
  assert.deepEqual(data.items,[old,first,scheduled])
  assert.equal(workIssue(d),'')
  const row={...elements[2],contentRevision:d.revision+1,work:{...data,items:data.items.map((r,i)=>({...r,id:r.id || 'new-'+i}))}}
  assert.ok(confirmedWork(d,row))
  const foreign={...row,work:{...row.work,items:[...row.work.items,{...newItem(),title:'Concurrent',id:'foreign'}]}}
  assert.equal(confirmedWork(d,foreign),false)
  const recurring={...scheduled,completed:true}
  const completion={...d,work:{...d.work,items:[newItem(),recurring]}}
  const advanced={...row,work:{...row.work,items:[{...recurring,id:'assigned'},{...scheduled,date:'2028-03-07',id:'successor'}]}}
  assert.ok(confirmedWork(completion,advanced))
  const applied=editorDraft(focus.id,row)
  applied.work.items[0].title='Unapplied'
  assert.equal(reviewEditor(applied,false).work.items[0].title,old.title)
  for(const change of [{id:old.id},{date:'2028-02-29'},{time:'03:00'},{recurrence:'monthly'},{references:['r']},{completed:true},{title:' '}]){
    d.work.items=[first,{...newItem(),...change}]
    assert.equal(submittedWork(d.work).items.length,2)
    assert.match(workIssue(d),/Item 2 needs a title/)
  }
  d.work.items=[{...first,date:'2027-02-29'}];assert.match(workIssue(d),/Item 1 needs a valid reminder date/)
  d.work.items=[{...first,time:'12:00'}];assert.match(workIssue(d),/Item 1 needs a date/)
  d.work.items=[{...first,date:'2027-01-01',time:'25:12'}];assert.match(workIssue(d),/Item 1 needs a valid local time/)
  d.work.items=[{...first,title:'😀'.repeat(81)}];assert.match(workIssue(d),/Item 1 title exceeds 320 UTF-8 bytes/)
  d.work.items=[newItem()]
  assert.deepEqual(submittedWork(d.work).items,[])
  d.savedWork={...d.work,items:[]}
  assert.equal(editorDirty(d),false)
})

test('drawn Text rectangles normalize all drag directions and use the strict rect-only request',async t=>{
  const {drawnTextRectangle,legalTextRectangle,placementAction}=await import('../src/element-geometry.ts')
  const {changeElements}=await import('../src/api.ts')
  const storage=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=> 'synthetic'}})
  t.after(()=>{if(storage)Object.defineProperty(globalThis,'sessionStorage',storage);else delete globalThis.sessionStorage})
  const actual=[]
  t.mock.method(globalThis,'fetch',async(path,init)=>{actual.push({path,body:JSON.parse(init.body)});return Response.json(focusFixture.detail)})
  const rect={x:-75,y:20,width:150,height:90}
  for(const [start,end] of [[[-75,20],[75,110]],[[75,20],[-75,110]],[[-75,110],[75,20]],[[75,110],[-75,20]]]){
    const draw=drawnTextRectangle({x:start[0],y:start[1]},{x:end[0],y:end[1]})
    assert.deepEqual(draw,rect)
    assert.ok(legalTextRectangle(draw))
  }
  for(const invalid of [{width:0},{height:0},{x:2**20+1},{width:1.5},{height:NaN}])assert.equal(legalTextRectangle({...rect,...invalid}),false)
  await changeElements(focusFixture.scope,{action:'create',type:'wb08.text',rect,focusId:'focus',revision:9})
  assert.deepEqual(actual,[{path:'/api/v1/focus/elements',body:{...focusFixture.scope,focusId:'focus',revision:9,action:'create',type:'wb08.text',rect}}])
  const press={pointerId:1,clientX:20,clientY:20}
  assert.equal(placementAction(press,{...press,clientX:120,type:'pointercancel'}),'cancel')
  assert.equal(placementAction(press,{...press,clientY:100,type:'lostpointercapture'}),'cancel')
})

test('Apply stays in the editor, Done exits after acknowledgement, and neither steals Overlay input',async()=>{
  const {finishEditorSave}=await import('../src/focus-text.ts')
  for(const finish of [true,false])for(const saved of [true,false])for(const overlay of [true,false]){
    const calls=[]
    const view={live:true,overlay,prompting:false,finish,answer:()=>assert.fail(),focusBody:()=>calls.push('field'),close:()=>calls.push('exit')}
    await finishEditorSave(Promise.resolve(saved),()=>view)
    assert.deepEqual(calls,overlay ? [] : !saved ? ['field'] : finish ? ['exit'] : [])
  }
})

test('View omits construction borders and retains the clipped content and keyboard entry',async()=>{
  const {card}=await projectComponents(),d=mixedDetail(),view=card(d,false),build=card(d,true)
  assert.match(view,/class="[^"]*\breading\b/);assert.doesNotMatch(build,/class="[^"]*\breading\b/)
  assert.match(view,/aria-keyshortcuts="Enter"/);assert.match(view,/data-work-item="two"/)
  assert.doesNotMatch(view,/data-handle=/)
  const css=readFileSync(new URL('../src/WorkspaceFocus.svelte',import.meta.url),'utf8')
  assert.match(css,/\.card\.reading,\.reading \.element \{border:0;border-radius:0;box-shadow:none\}/)
  assert.match(css,/\.reading \.content:focus-visible \{outline:none\}/)
  assert.match(css,/\.reading \.content:focus-visible::after \{[^}]*width:\.8rem;height:\.8rem;[^}]*border-left:3px[^}]*border-bottom:3px/)
  assert.match(css,/forced-colors:active[^}]*border-color:Highlight/)
})

test('Overlay return waits for re-enabled item fields and restores the exact role and caret only for the current input owner',async t=>{
  const {restoreProjectFocus,captureCaret}=await import('../src/focus-text.ts')
  const calls=[]
  class Field{
    constructor(role){this.dataset={role};this.isConnected=true;this.disabled=false}
    selectionStart=2;selectionEnd=6;selectionDirection='backward'
    getClientRects(){return [{}]}
    closest(){return null}
    matches(selector){return selector===':disabled' && this.disabled}
    focus(){calls.push(this.dataset.role)}
    setSelectionRange(...args){calls.push(args)}
  }
  for(const name of ['HTMLInputElement','HTMLTextAreaElement']){
    const old=Object.getOwnPropertyDescriptor(globalThis,name)
    Object.defineProperty(globalThis,name,{configurable:true,value:Field})
    t.after(()=>{if(old)Object.defineProperty(globalThis,name,old);else delete globalThis[name]})
  }
  const item=new Field('item-title-list-existing'),fallback=new Field('work-title-list')
  const range=captureCaret(item)
  item.disabled=true
  let release,current=true
  const render=new Promise(resolve=>{release=resolve}).then(()=>item.disabled=false)
  const restoration=restoreProjectFocus(render,()=>current,()=>[item,fallback],range)
  assert.deepEqual(calls,[])
  release();await restoration
  assert.deepEqual(calls,[item.dataset.role,[2,6,'backward']])
  calls.length=0;item.isConnected=false
  const rebound=new Field(item.dataset.role)
  await restoreProjectFocus(Promise.resolve(),()=>true,()=>[item,rebound,fallback],range)
  assert.deepEqual(calls,[item.dataset.role,[2,6,'backward']])
  calls.length=0
  await restoreProjectFocus(Promise.resolve(),()=>true,()=>[item,fallback],range)
  assert.deepEqual(calls,[fallback.dataset.role])
  calls.length=0
  const stale=restoreProjectFocus(Promise.resolve(),()=>current,()=>[rebound],range)
  current=false;await stale
  assert.deepEqual(calls,[])
})

function sliceETable(){
  return {title:'Inventory',columns:[
    {id:'n',name:'Number',type:'decimal'},{id:'flag',name:'Flag',type:'boolean'},
    {id:'ref',name:'Entity',type:'entity'},{id:'p',type:'projection',name:'Population',entityColumnId:'ref',attributeId:'schema'}
  ],rows:[
    {id:'a',cells:{n:'9007199254740993.00000000000001',ref:'entity'}},
    {id:'b',cells:{n:'9007199254740993.00000000000002',flag:'false'}},
    {id:'c',cells:{}},{id:'d',cells:{n:'-0.0000000000000001'}},{id:'e',cells:{n:'0'}}
  ]}
}

test('Table values, anchored edits, filters and sort retain exact literal precision and manual row identity',async()=>{
  const {compareDecimal,tableReader,visibleRows,conversionPreview,validLiteral,reorder,copyStructured}=await import('../src/structured-content.ts')
  const value=sliceETable()
  const read=tableReader(value,[],[])
  assert.deepEqual(read(value.rows[1],value.columns[1]),{label:'false',value:'false',type:'boolean'})
  assert.equal(read(value.rows[2],value.columns[1]).value,undefined)
  assert.equal(read(value.rows[4],value.columns[0]).value,'0')
  value.sort={columnId:'n',descending:false}
  assert.deepEqual(visibleRows(value,read).map(r=>r.id),['d','e','a','b','c'])
  value.sort.descending=true
  assert.deepEqual(visibleRows(value,read).map(r=>r.id),['b','a','e','d','c'])
  assert.equal(compareDecimal('-0.000','0'),0)
  assert.equal(compareDecimal('+.05','0.0500'),0)
  assert.ok(compareDecimal('-12.','-.5')<0)
  assert.equal(compareDecimal('-12.01','-12.001')<0,true)
  assert.equal(compareDecimal('01.0100','1.01'),0)
  value.filter={columnId:'flag',text:'false'}
  const selected=value.rows[1]
  assert.deepEqual(visibleRows(value,read).map(r=>r.id),[selected.id])
  selected.cells.flag='true'
  assert.deepEqual(visibleRows(value,read),[])
  assert.equal(value.rows.find(r=>r.id===selected.id).cells.flag,'true')
  assert.deepEqual(value.rows.map(r=>r.id),['a','b','c','d','e'])
  const sample=[{id:'r1',cells:{n:'+9007199254740993999'}},{id:'r2',cells:{n:'3.2'}},{id:'empty',cells:{}}]
  assert.deepEqual(conversionPreview(sample,value.columns[0],'integer',[]),[
    {rowId:'r1',before:'+9007199254740993999',after:'+9007199254740993999',valid:true},
    {rowId:'r2',before:'3.2',after:'3.2',valid:false}])
  assert.equal(sample[0].cells.n,'+9007199254740993999')
  assert.equal(validLiteral('2027-02-29','date'),false)
  assert.equal(validLiteral('2028-02-29','date'),true)
  assert.deepEqual(reorder(sample,0,2).map(r=>r.id),['r2','empty','r1'])
  assert.deepEqual(copyStructured(value,'wb03.table').rows.map(r=>r.id),['a','b','c','d','e'])
})

test('live projections distinguish missing, unavailable, incompatible, empty and renamed schema data',async()=>{
  const {tableReader,referenceIds}=await import('../src/structured-content.ts')
  const value=sliceETable(),r=value.rows[0],projection=value.columns[3]
  const entity={id:'entity',kind:'entity',domain:'domain',name:'Record',alias:'Alias'}
  const schema={id:'schema',kind:'schema',parentId:'domain',valueType:'integer',name:'Population'}
  const a={id:'attribute',kind:'attribute',parentId:entity.id,schemaId:schema.id,valueType:'integer',value:'0'}
  const live=source=>({id:source.id,status:'available',source})
  const resolved=[live(entity),live(schema)]
  const projected=(sources,catalog)=>tableReader(value,catalog,sources)(r,projection)
  assert.deepEqual(referenceIds(value).sort(),['entity','schema'])
  assert.deepEqual(projected(resolved,[a]),{label:'0',value:'0',type:'integer'})
  assert.equal(projected([live({...entity,alias:'Changed'}),live({...schema,name:'Renamed'})],[{...a,value:'20'}]).value,'20')
  assert.equal(projected(resolved,[]).label,'Empty')
  assert.equal(projected(resolved,undefined).label,'Unavailable')
  assert.equal(projected([live(entity),{id:'schema',status:'missing'}],[a]).label,'Missing')
  assert.equal(projected([live({...entity,domain:'other'}),live(schema)],[a]).label,'Incompatible')
  assert.ok(!(projection.id in r.cells))
})

test('five Workbenches render one mixed Focus and preserve native content in all three presentations',async()=>{
  const rendered=await projectComponents(),d=mixedDetail()
  const base=d.elements[0]
  const kanban={...base,type:'wb01.kanban',id:'column',order:3,structured:{title:'Planning',cards:[{id:'card-1',title:'<Card>',body:'Literal note',references:[]}]}}
  const table={...base,type:'wb03.table',id:'table',order:4,structured:sliceETable()}
  const mixed={...d,elements:[...d.elements,kanban,table]}
  for(const html of [rendered.card(mixed,false),rendered.expanded(mixed,'ready',false)]){
    assert.match(html,/Planning/);assert.match(html,/&lt;Card>/);assert.match(html,/data-card-id="card-1"/)
    assert.match(html,/role="table" aria-label="Inventory"/);assert.match(html,/9007199254740993\.00000000000002/)
    assert.doesNotMatch(html,/Add row|Add card|Confirm type change/)
  }
  const k=rendered.editor(mixed,focusFixture.scope,false,[],'column')
  const t=rendered.editor(mixed,focusFixture.scope,false,[],'table')
  assert.match(k,/data-role="column-title-column"/);assert.match(k,/Add card/)
  assert.match(t,/data-role="table-options-table"/);assert.match(t,/Add row/);assert.doesNotMatch(t,/Larger authoring area/)
  for(const h of [k,t])assert.match(h,/aria-label="Editor actions"/)
})

test('structured conflict, cancellation and acknowledgement retain child IDs and typed cell drafts',async()=>{
  const {editorDraft,reviewEditor,reconcileEditor,editorDirty}=await import('../src/work-draft.ts')
  const d=mixedDetail(),typed={...d.elements[0],id:'table',type:'wb03.table',structured:sliceETable()}
  const draft=editorDraft(d.focus.id,typed)
  draft.structured.rows[0].cells.n='97.1500'
  const concurrent={...typed,contentRevision:typed.contentRevision+1,structured:{...typed.structured,columns:typed.structured.columns.slice(1)}}
  const conflicted=reconcileEditor(draft,{...d,elements:[concurrent]})
  assert.equal(conflicted.structured.rows[0].cells.n,'97.1500')
  assert.ok(conflicted.conflict)
  assert.equal(reviewEditor(conflicted,true),conflicted)
  const remote=structuredClone(typed.structured)
  remote.rows.reverse();remote.rows[0].cells.flag='true'
  const independent=reconcileEditor(draft,{...d,elements:[{...concurrent,structured:remote}]})
  const rebased=reviewEditor(independent,true)
  assert.equal(rebased.conflict,undefined);assert.equal(rebased.revision,concurrent.contentRevision)
  assert.deepEqual(rebased.structured.rows.map(r=>r.id),remote.rows.map(r=>r.id))
  assert.equal(rebased.structured.rows[0].cells.flag,'true')
  assert.equal(rebased.structured.rows.find(r=>r.id==='a').cells.n,'97.1500')
  assert.equal(reviewEditor(conflicted,false).structured.columns[0].id,'flag')
  const saved={...typed,contentRevision:typed.contentRevision+1,structured:draft.structured}
  const ack=reconcileEditor(draft,{...d,elements:[saved]})
  assert.equal(editorDirty(ack),false)
  ack.structured.title='Unapplied title'
  assert.equal(reviewEditor(ack,false).structured.rows[0].cells.n,'97.1500')
  assert.equal(reviewEditor(ack,false).structured.title,'Inventory')
})

test('Kanban drop and stable child addressing preserve all unrelated cards and underlying order',async()=>{
  const {cardDropIndex,reorder}=await import('../src/structured-content.ts')
  const ids=['one','two','three']
  assert.deepEqual(reorder(ids,0,cardDropIndex(ids,'two',true,'one')),['two','one','three'])
  assert.deepEqual(reorder(ids,2,cardDropIndex(ids,'one',false,'three')),['three','one','two'])
  assert.deepEqual(reorder(ids,1,cardDropIndex(ids,'two',true,'two')),ids)
  assert.equal(cardDropIndex(ids,undefined,false),3)
  assert.equal(cardDropIndex(ids,'one',false),0)
  assert.equal(cardDropIndex([],'gone',false),0)
})

test('conversion checks the last applied source literals as well as the pending cells',async()=>{
  const {structuredIssue,conversionPreview}=await import('../src/structured-content.ts')
  const stored={title:'Meter',columns:[{id:'n',name:'Count',type:'text'}],rows:[{id:'r',cells:{n:'Old text'}}]}
  const pending=structuredClone(stored)
  pending.rows[0].cells.n='42'
  assert.equal(conversionPreview(pending.rows,pending.columns[0],'integer',[],stored.rows)[0].valid,false)
  pending.columns[0].type='integer'
  assert.match(structuredIssue(pending,'wb03.table',stored),/before converting Count/)
  stored.rows[0].cells.n='42'
  assert.equal(structuredIssue(pending,'wb03.table',stored),'')
  delete pending.rows[0].cells.n
  assert.match(structuredIssue(pending,'wb03.table',stored),/before converting Count/)
  assert.match(structuredIssue({title:'Ready',cards:[{id:'c',title:'🎉'.repeat(81),references:[]}]},'wb01.kanban'),/Card 1 title exceeds/)
})

test('exponential Entity projections sort by exact magnitude, with missing and empty cells last in both directions',async()=>{
  const {tableReader,visibleRows,compareDecimal,validLiteral}=await import('../src/structured-content.ts')
  const table=sliceETable(),projection=table.columns[3],schema={id:'schema',kind:'schema',parentId:'domain',valueType:'decimal'}
  const values=[undefined,'1e2','9.999999999999999999E+1','-1e-1000','+.01e+2','-0e999','','1.E+0']
  const catalog=[schema],resolved=[{id:schema.id,status:'available',source:schema}]
  table.rows=values.map((value,i)=>{
    const id='e'+i,entity={id,kind:'entity',domain:'domain',name:id}
    resolved.push({id,status:'available',source:entity})
    catalog.push(entity,{id:'a'+i,kind:'attribute',parentId:id,schemaId:schema.id,valueType:'decimal',...(value===undefined?{}:{value})})
    return {id,cells:{ref:id}}
  })
  const read=tableReader(table,catalog,resolved)
  for(const index of [0,6])assert.deepEqual(read(table.rows[index],projection),{label:'Empty'})
  table.sort={columnId:projection.id,descending:false}
  assert.deepEqual(visibleRows(table,read).map(r=>r.id),['e3','e5','e4','e7','e2','e1','e0','e6'])
  table.sort.descending=true
  assert.deepEqual(visibleRows(table,read).map(r=>r.id),['e1','e2','e4','e7','e5','e3','e0','e6'])
  assert.equal(compareDecimal('100000000000000000001e-20','1.00000000000000000001'),0)
  assert.equal(validLiteral('1e2','decimal'),false)
  const literal={columns:[{id:'name',name:'Name',type:'text'}],rows:[{id:'empty',cells:{name:''}},{id:'absent',cells:{}},{id:'full',cells:{name:'x'}}]}
  for(const descending of [false,true]){
    literal.sort={columnId:'name',descending}
    assert.deepEqual(visibleRows(literal,tableReader(literal,[],[])).map(r=>r.id),['full','empty','absent'])
  }
})

test('Table row names follow IDs through rename, clear, rebase and all three sorted presentations',async()=>{
  const {copyStructured,renameRow,rowLabels,structuredIssue,visibleRows,tableReader}=await import('../src/structured-content.ts')
  const {editorDraft,editorDirty,reconcileEditor,reviewEditor}=await import('../src/work-draft.ts')
  const {card,expanded,editor}=await projectComponents()
  const d=mixedDetail(),sheet=sliceETable()
  sheet.rows[0].cells.ref='019df794-d00b-71af-98c4-bb39ffb75475'
  renameRow(sheet.rows[0],'North <unit>')
  sheet.sort={columnId:'n',descending:true}
  const table={...d.elements[0],id:'table-with-rows',type:'wb03.table',structured:sheet}
  const detail={...d,elements:[table]}
  const labels=rowLabels(sheet.rows)
  assert.deepEqual(visibleRows(sheet,tableReader(sheet,[],[])).map(r=>labels.get(r.id)),['2','North <unit>','5','4','3'])
  for(const html of [card(detail,false),expanded(detail,'ready',false)]){
    assert.match(html,/role="rowheader"[^>]*>2<\/b>[\s\S]*role="rowheader"[^>]*>North &lt;unit>/)
    assert.doesNotMatch(html,/<unit>/)
  }
  const editing=editor(detail,focusFixture.scope)
  assert.match(editing,/aria-label="Rename row North (?:&lt;|<)unit>/)
  assert.match(editing,/scope="row"[\s\S]*Rename row North/)
  const draft=editorDraft(d.focus.id,table)
  renameRow(draft.structured.rows[0],'')
  assert.equal(copyStructured(draft.structured,table.type).rows[0].name,undefined)
  assert.equal(rowLabels(draft.structured.rows).get('a'),'1')
  renameRow(draft.structured.rows[0],'North <unit>');assert.equal(editorDirty(draft),false)
  renameRow(draft.structured.rows[0],'Renamed')
  const remote=copyStructured(sheet,table.type)
  remote.rows.reverse()
  renameRow(remote.rows[0],'Other writer')
  remote.rows.find(r=>r.id==='a').cells.flag='false'
  const conflict=reconcileEditor(draft,{...d,elements:[{...table,contentRevision:table.contentRevision+1,structured:remote}]})
  const rebased=reviewEditor(conflict,true)
  assert.deepEqual(rebased.structured.rows.map(r=>r.id),remote.rows.map(r=>r.id))
  assert.equal(rebased.structured.rows[0].name,'Other writer')
  assert.equal(rebased.structured.rows.at(-1).name,'Renamed')
  assert.equal(rebased.structured.rows.at(-1).cells.flag,'false')
  const filtered={...rebased.structured,filter:{columnId:'flag',text:'false'}}
  assert.deepEqual(visibleRows(filtered,tableReader(filtered,[],[])).map(r=>r.id),['b','a'])
  renameRow(draft.structured.rows[0],'')
  const cleared=reviewEditor({...draft,conflict:conflict.conflict},true)
  assert.equal(cleared.structured.rows.at(-1).name,undefined)
  assert.equal(reviewEditor(conflict,false).structured.rows.at(-1).name,'North <unit>')
  const gone={...remote,rows:remote.rows.filter(r=>r.id!=='a')}
  const removed=reconcileEditor(draft,{...d,elements:[{...table,contentRevision:table.contentRevision+1,structured:gone}]})
  assert.equal(reviewEditor(removed,true),removed)
  assert.equal(structuredIssue(cleared.structured,table.type),'')
  renameRow(cleared.structured.rows[0],' ')
  assert.match(structuredIssue(cleared.structured,table.type),/Row 1/)
})

test('only Project initiation asks for a Workbench and the frozen request includes just that type’s fields',async()=>{
  const {genesisForm}=await projectComponents()
  const kinds=['wb08.text','wb07.milestone','wb09.list','wb01.kanban','wb03.table','empty']
  for(const initialType of kinds){
    const form=genesisForm('recoverable Text',false,initialType)
    const attempt=createFocusAttempt(crypto.randomUUID(),11,'recoverable Text',{x:56,y:91},initialType,3,5)
    assert.equal(attempt.command.initialType,initialType)
    assert.equal(attempt.command.body,initialType==='wb08.text'?'recoverable Text':'')
    assert.equal('rowCount' in attempt.command,initialType==='wb03.table')
    assert.equal('columnCount' in attempt.command,initialType==='wb03.table')
    if(initialType==='empty')assert.doesNotMatch(form,/First Element|deferred|textarea|Table size/)
    else assert.equal((form.match(/ · deferred/g) ?? []).length,0)
    if(initialType==='wb03.table'){
      assert.match(form,/Table size/);assert.deepEqual([attempt.command.rowCount,attempt.command.columnCount],[3,5])
    }
    const saved={requestId:attempt.command.requestId,focusId:'focus',elementId:initialType==='empty'?'':'element'}
    let creates=0
    const api={genesis:async()=>{creates++;throw new Error('response interrupted')},receipt:async()=>saved}
    assert.deepEqual(await attempt.submit(api,focusFixture.scope),saved)
    assert.deepEqual(await attempt.submit(api,focusFixture.scope),saved)
    assert.equal(creates,1)
  }
})

test('empty Focus stays editable from both presentations, and an empty expanded viewer picks up its first live Element',async()=>{
  const {editor,expanded,card,ExpandedSession}=await projectComponents()
  const d=focusFixture.detail,empty={...d,focus:{...d.focus,elementCount:0},elements:[]}
  const edit=editor(empty,focusFixture.scope)
  assert.match(edit,/No Elements/);assert.match(edit,/Add Element/);assert.match(edit,/Choose Workbench/)
  assert.doesNotMatch(edit,/recover-text|edit-text-|This Element is no longer available/)
  assert.match(edit,/<button(?![^>]*disabled)[^>]*>Done</)
  assert.match(expanded(empty),/No Elements[\s\S]*data-role="expanded-edit" aria-disabled="false"/)
  assert.doesNotMatch(expanded(empty),/Unavailable Element/)
  assert.match(card(empty),/data-focus-actions=/)
  const viewer=new ExpandedSession(empty)
  viewer.accept({...d,focus:{...d.focus,revision:d.focus.revision+1}})
  assert.equal(viewer.selectedElementId,d.elements[0].id)
  const last=d.elements[0],{taskAllowed}=await import('../src/element-geometry.ts')
  assert.equal(taskAllowed('delete',[last],[last.id]),true)
  assert.equal(taskAllowed('delete',[{...last,locked:true}],[last.id]),false)
})

test('Table insertion commits selected dimensions at the visible origin and opens the spatial grid on the first cell',async()=>{
  const {tableInsertion}=await import('../src/element-geometry.ts')
  for(const [rows,columns] of [[1,1],[2,2],[3,5],[32,32]]){
    assert.deepEqual(tableInsertion(-17.2,119.7,rows,columns),{action:'create',type:'wb03.table',x:-17,y:120,rowCount:rows,columnCount:columns})
  }
  for(const [rows,columns] of [[0,2],[2,33],[4.2,2],[2,NaN],[32,undefined]])assert.equal(tableInsertion(0,0,rows,columns),undefined)
  const {tableSize,editor}=await projectComponents()
  assert.match(tableSize(0,2),/<button type="button" disabled[^>]*>Insert Table</)
  assert.match(tableSize(),/aria-label="Insert Table with 3 rows and 4 columns"/)
  const d=focusFixture.detail
  const table={...d.elements[0],type:'wb03.table',structured:{title:'New Table',columns:[{id:'col',type:'text',name:'Column 1'}],rows:[{id:'row',cells:{}}]}}
  const html=editor({...d,elements:[table]},focusFixture.scope)
  assert.match(html,/<input[^>]*aria-label="Column 1"[^>]*data-role="cell-row-col"/)
  assert.equal((html.match(/<table\b/g) ?? []).length,1)
  assert.match(html,/aria-expanded="false"[^>]*>Table options</)
  assert.doesNotMatch(html,/Larger authoring area|Conversion preview/)
})

test('Table configuration lives in the Elements rail outside the rotated spatial grid',async()=>{
  const {editor}=await projectComponents(),d=focusFixture.detail
  const table={...d.elements[0],type:'wb03.table',rotation:90,
    rect:{x:-100,y:150,width:40,height:32},structured:{title:'Inventory',
      columns:[{id:'quantity',type:'integer',name:'Quantity'}],rows:[{id:'lot',cells:{quantity:'007'}}]}}
  const html=editor({...d,elements:[table]},focusFixture.scope)
  const rail=html.match(/<aside[^>]*aria-label="Editor tools"[\s\S]*?<\/aside>/)?.[0]
  const plane=html.slice(html.indexOf('</aside>')+8)
  assert.ok(rail)
  assert.match(rail,/id="editor-elements"[\s\S]*<details[^>]*id="table-settings-/)
  assert.match(rail,/Table name/);assert.match(rail,/data-role="column-name-quantity"/)
  assert.match(rail,/Remove row…/);assert.match(rail,/Manual order/);assert.match(rail,/All rows/)
  assert.doesNotMatch(rail,/data-role="cell-lot-quantity"|<table\b/)
  assert.match(plane,/rotate\(90deg\)/)
  assert.match(plane,/aria-controls="table-settings-[^"]+" aria-expanded="false"/)
  assert.match(plane,/data-role="cell-lot-quantity"[^>]*value="007"/)
  assert.doesNotMatch(plane,/table-title-|column-name-|Remove row…|Manual order|All rows/)
})

test('ordinary expanded selection recovers on removal and repopulation while reference targets remain pinned',async()=>{
  const {ExpandedSession,expanded}=await projectComponents()
  const d=focusFixture.detail,original=d.elements[0],fresh={...original,id:'replacement'}
  const update=(revision,elements)=>({...d,focus:{...d.focus,elementCount:elements.length,revision},elements})
  const start=update(1,[original]),empty=update(2,[]),populated=update(3,[fresh])
  const ordinary=new ExpandedSession(start)
  ordinary.accept(empty)
  assert.equal(ordinary.selectedElementId,'')
  ordinary.accept(populated)
  assert.equal(ordinary.selectedElementId,fresh.id)
  assert.match(expanded(populated,'ready',false,[],ordinary.selectedElementId),/data-role="expanded-edit" aria-disabled="false"/)
  ordinary.accept(empty)
  assert.equal(ordinary.selectedElementId,fresh.id)
  ordinary.accept(update(4,[original]))
  assert.equal(ordinary.selectedElementId,original.id)
  const linked=new ExpandedSession(start,original.id,'original-item')
  linked.accept(empty)
  const missing=expanded(empty,'ready',false,[],linked.selectedElementId,linked.selectedItemId)
  assert.match(missing,/Unavailable Element/);assert.match(missing,/data-role="expanded-edit" aria-disabled="true"/)
  linked.accept(populated)
  assert.equal(linked.selectedElementId,original.id)
  assert.equal(linked.selectedItemId,'original-item')
  assert.match(expanded(populated,'ready',false,[],linked.selectedElementId,linked.selectedItemId),/Unavailable Element/)
})

test('Draw captures reversed signed geometry, bounded long strokes and empty-area cancellation',async()=>{
  const {newDraw,makeMark,sampleStroke,strokePointLimit}=await import('../src/visual-geometry.ts')
  const {visualIssue}=await import('../src/visual-draft.ts')
  const samples=[{x:8,y:4},{x:1,y:3},{x:-2,y:-6}]
  for(const kind of ['ellipse','rectangle','line','arrow','freehand']){
    const mark=makeMark(newDraw(kind),samples)
    assert.deepEqual(mark.rect,{x:-2,y:-6,width:10,height:10})
    assert.equal(visualIssue(mark),'')
    assert.equal(mark.draw.points.length,['ellipse','rectangle'].includes(kind)?0:kind==='freehand'?3:2)
    if(mark.draw.points.length){
      assert.deepEqual(mark.draw.points[0],{x:1,y:1});assert.deepEqual(mark.draw.points.at(-1),{x:0,y:0})
    }
  }
  assert.equal(makeMark(newDraw(),[samples[0],samples[0]]),undefined)
  assert.equal(makeMark(newDraw(),[{x:Infinity,y:0},samples[0]]),undefined)
  let points=[]
  for(let i=0;i<6400;i++)points=sampleStroke(points,{x:i,y:i%50})
  assert.ok(points.length<=strokePointLimit);assert.equal(points[0].x,0);assert.equal(points.at(-1).x,6399)
  assert.equal(visualIssue(makeMark(newDraw('freehand'),points)),'')
})

test('locked connectors use both rotated poses for live endpoints, head and stroke in fit bounds',async()=>{
  const {worldPoint,localPoint,newDraw,drawPoints,visualBounds,arrowHead}=await import('../src/visual-geometry.ts')
  const {compositionBounds}=await import('../src/expanded-camera.ts')
  const {previewElement}=await import('../src/element-geometry.ts')
  const target={id:'t',rect:{x:-190,y:430,width:140,height:28},rotation:-30}
  const mark={id:'m',rect:{x:0,y:90,width:50,height:25},rotation:95,locked:true,
    draw:{...newDraw('arrow'),width:16,points:[{x:.1,y:.3},{x:1,y:1}],end:{targetId:'t',x:.2,y:.4}}}
  for(const op of [undefined,{action:'move',dx:50,dy:-17},{action:'rotate',degrees:-25},{action:'resize',rect:{x:80,y:230,width:90,height:200}}]){
    const moved=previewElement(target,['t'],op),pts=drawPoints(mark,[moved,mark])
    const endpoint=worldPoint(mark,{x:pts[1].x/50,y:pts[1].y/25}),anchor=worldPoint(moved,mark.draw.end)
    assert.ok(Math.hypot(endpoint.x-anchor.x,endpoint.y-anchor.y)<1e-9)
    const local=localPoint(moved,anchor)
    assert.ok(Math.abs(local.x-.2)<1e-10 && Math.abs(local.y-.4)<1e-10)
    const b=visualBounds(mark,[moved]),fit=compositionBounds([moved,mark]),extent=editorBounds([mark,moved])
    for(const p of [...pts,...arrowHead(pts,16)]){
      const w=worldPoint(mark,{x:p.x/50,y:p.y/25})
      const pad=pts.includes(p)?8:0
      assert.ok(w.x-pad>=b.x-1e-9 && w.y+pad<=b.y+b.height+1e-9)
    }
    assert.ok(fit.x<=b.x && fit.y<=b.y && extent.left<fit.x && extent.top<fit.y)
  }
  assert.deepEqual(drawPoints(mark,[]).at(-1),{x:50,y:25})
  const ellipse={...mark,rotation:90,draw:{...newDraw('ellipse'),width:4}}
  assert.deepEqual(visualBounds(ellipse,[]),{x:10.5,y:75.5,width:29,height:54})
})

test('oriented image placement, cover, contain, bounded crop handles and aspect-aware Tasks',async()=>{
  const {cropCorner,imageFrame,newImage,placementDimensions}=await import('../src/visual-geometry.ts')
  const {gestureOperation,taskAllowed}=await import('../src/element-geometry.ts')
  const im=newImage('source'),crop={x:.25,y:.25,width:.5,height:.5}
  assert.deepEqual(placementDimensions(600,1200),{width:160,height:320})
  assert.deepEqual(cropCorner(crop,{x:-3,y:-1},'nw'),{x:0,y:0,width:.75,height:.75})
  assert.deepEqual(cropCorner(crop,{x:4,y:3},'se'),{x:.25,y:.25,width:.75,height:.75})
  const squeezed=cropCorner(crop,{x:1,y:1},'nw')
  assert.ok(squeezed.width>0 && squeezed.height>0 && squeezed.x+squeezed.width===.75)
  assert.deepEqual(imageFrame(50,50,200,100,{...im,crop}),{x:0,y:12.5,width:50,height:25})
  assert.deepEqual(imageFrame(50,50,200,100,{...im,crop,fit:'cover'}),{x:-25,y:0,width:100,height:50})
  const row={type:'wb06.image',id:'a',rotation:0,image:im,rect:{x:0,y:0,width:100,height:50}}
  const resize=image=>gestureOperation('resize',{...row,image},['a'],{x:0,y:0},{x:25,y:0}).rect
  assert.deepEqual(resize(im),{x:0,y:0,width:120,height:60})
  assert.deepEqual(resize({...im,aspect:false}),{x:0,y:0,width:125,height:50})
  assert.equal(taskAllowed('rotate',[{...row,groupId:'t'}],['a']),false)
})

test('visual Genesis freezes the first payload and visual drafts preserve updates through conflict and deletion',async()=>{
  const {newImage,makeMark,newDraw}=await import('../src/visual-geometry.ts')
  const {visualChange,visualIssue}=await import('../src/visual-draft.ts')
  const {editorDraft,editorDirty,reconcileEditor,reviewEditor}=await import('../src/work-draft.ts')
  const f=focusFixture.detail,base=f.elements[0]
  for(const placement of [{image:newImage('source'),rect:base.rect},makeMark(newDraw('line'),[{x:-10,y:20},{x:80,y:20}])]){
    const type='image' in placement?'wb06.image':'wb04.draw',key=type==='wb06.image'?'image':'draw'
    const first=createFocusAttempt('same-request',3,'',{x:10,y:20},type,2,2,placement)
    assert.deepEqual(first.command.initialRect,placement.rect);assert.deepEqual(first.command[key],placement[key])
    const frozen=structuredClone(first.command)
    placement[key].opacity=.9
    assert.deepEqual(first.command,frozen)
    const row={...base,type,[key]:placement[key]},draft=editorDraft(f.focus.id,row)
    assert.equal(editorDirty(draft),false)
    draft.visual[key].opacity=.5
    assert.equal(visualChange(draft).contentRevision,row.contentRevision)
    assert.equal(editorDirty(draft),true);assert.equal(row[key].opacity,.9)
    const changed={...row,contentRevision:row.contentRevision+1,[key]:{...row[key],opacity:.8}}
    const conflict=reconcileEditor(draft,{...f,elements:[changed]})
    assert.equal(conflict.conflict.revision,changed.contentRevision)
    const retained=reviewEditor(conflict,true)
    assert.equal(visualChange(retained)[key].opacity,.5);assert.equal(retained.revision,changed.contentRevision)
    assert.equal(editorDirty(reviewEditor(conflict,false)),false)
    assert.equal(reconcileEditor(retained,undefined).missing,true)
    assert.equal(visualIssue({[key]:{...row[key],opacity:NaN}}).length>0,true)
  }
})

test('preview leases share serial decoding and evict by revision, release, failure and profile retirement',async()=>{
  const {ImagePreviews}=await import('../src/image-previews.ts')
  const loads=[],closed=[]
  let active=0,peak=0,fail=true
  const cache=new ImagePreviews(async(id,signal)=>{
    loads.push(id);peak=Math.max(peak,++active)
    await Promise.resolve();active--;signal.throwIfAborted()
    if(id==='retry' && fail){fail=false;throw Error('unavailable')}
    return {blob:new Blob([id]),width:4000,height:2000}
  },async blob=>{
    const id=await blob.text()
    return {width:2,height:2,close:()=>closed.push(id)}
  },16)
  const a=cache.acquire('a',2),other=cache.acquire('a',2),b=cache.acquire('b')
  assert.equal((await a.ready).width,4000);assert.equal(await other.ready,await a.ready)
  await b.ready;assert.deepEqual(loads,['a','b']);assert.equal(peak,1)
  a.release();assert.deepEqual(closed,[]);other.release();assert.deepEqual(closed,['a'])
  b.release()
  const cancel=cache.acquire('cancel');cancel.release();await assert.rejects(cancel.ready)
  assert.ok(!loads.includes('cancel'))
  const bad=cache.acquire('retry');await assert.rejects(bad.ready);bad.release()
  const good=cache.acquire('retry');await good.ready;good.release()
  const next=cache.acquire('a',3);await next.ready;cache.clear()
  assert.equal(closed.filter(id=>id==='a').length,1);next.release()
  assert.equal(closed.filter(id=>id==='a').length,2)
  const final=cache.acquire('a',3);await final.ready;final.release();cache.clear()
  assert.equal(loads.filter(id=>id==='a').length,3)
})

test('nine Workbenches share ordered projections, compatible Tasks and contextual editing',async()=>{
  const {card,expanded,editor,genesisForm}=await projectComponents(),d=mixedDetail(),base=d.elements[0]
  const {newDraw,newImage}=await import('../src/visual-geometry.ts')
  const board={...base,id:'board',type:'wb01.kanban',structured:{title:'Tasks board',cards:[]}}
  const table={...base,id:'table',type:'wb03.table',structured:sliceETable()}
  const line={...base,id:'connector',type:'wb04.draw',draw:{...newDraw('arrow'),points:[{x:0,y:1},{x:1,y:0}],end:{targetId:table.id,x:0,y:.5}}}
  const image={...base,id:'picture',type:'wb06.image',image:newImage('source')}
  const found=[{id:'source',status:'available',source:{id:'source',name:'Pond.png',kind:'file',revision:1}}]
  const {sheet,chart}=calculationRows()
  const elements=[...d.elements,board,table,line,image,sheet,chart].map((el,order)=>({...el,order}))
  const detail={...d,focus:{...d.focus,elementCount:elements.length},elements}
  assert.equal(new Set(elements.map(el=>el.type)).size,9)
  const {taskAllowed}=await import('../src/element-geometry.ts')
  const ids=elements.map(el=>el.id)
  for(const action of ['move','duplicate','layer','align','group','ungroup','lock','delete']){
    assert.ok(taskAllowed(action,elements,ids),action)
  }
  for(const action of ['resize','rotate'])assert.ok(taskAllowed(action,elements,[sheet.id]),action)
  assert.ok(taskAllowed('unlock',elements.map(el=>({...el,locked:true})),ids))
  for(const html of [card(detail,false,found),expanded(detail,'ready',false,found,line.id),editor(detail,focusFixture.scope,false,found,line.id)]){
    for(const visible of ['Materials','Review &lt;copy>','Tasks board','Inventory','arrow drawing','<polygon','Pond.png','<canvas','aria-label="Spreadsheet"','Hours'])assert.ok(html.includes(visible),visible)
  }
  const drawEditor=editor(detail,focusFixture.scope,false,found,line.id)
  assert.match(drawEditor,/Draw options/);assert.match(drawEditor,/Start anchor/);assert.match(drawEditor,/Adjust point 2/)
  const imageEditor=editor(detail,focusFixture.scope,false,found,image.id)
  for(const label of ['Image options','Replace image','Crop image','Preserve aspect','Pond.png'])assert.ok(imageEditor.includes(label))
  assert.match(genesisForm('',false,'wb04.draw'),/Draw on composition/)
  assert.match(genesisForm('',false,'wb06.image'),/Import image/)
})

test('Draw pointer release uses the initiating style, pointer and composition revision',async()=>{
  const {MarkCapture,newDraw}=await import('../src/visual-geometry.ts')
  const brush=newDraw('freehand'),start={x:-20,y:0},end={x:40,y:80}
  const capture=new MarkCapture(4,9,brush,start)
  brush.width=48
  assert.equal(capture.update(6,end),undefined)
  assert.equal(capture.release(6,9,end),undefined)
  assert.equal(capture.release(4,10,end),undefined)
  assert.equal(capture.update(4,{x:10,y:60}).draw.points.length,2)
  const mark=capture.release(4,9,end)
  assert.deepEqual(mark.rect,{x:-20,y:0,width:60,height:80})
  assert.equal(mark.draw.width,3);assert.equal(mark.draw.points.length,3)
  assert.equal(new MarkCapture(1,1,newDraw('line'),start).release(1,1,start),undefined)
})

test('expanded and editor Draw hit targets follow open holes, filled shapes, thin paths and the arrow tip',async()=>{
  const {newDraw}=await import('../src/visual-geometry.ts')
  const {expanded,editor}=await projectComponents(),d=focusFixture.detail,base=d.elements[0]
  for(const kind of ['ellipse','rectangle','freehand','line','arrow']){
    const draw={...newDraw(kind),width:1,points:['ellipse','rectangle'].includes(kind)?[]:[{x:0,y:0},{x:1,y:1}]}
    const detail={...d,elements:[base,{...base,id:'hit',type:'wb04.draw',draw}]}
    for(const html of [expanded(detail),editor(detail,focusFixture.scope)]){
      const mark=html.match(/<svg[^>]*aria-label="[^"]+ drawing"[\s\S]*?<\/svg>/)?.[0]
      assert.ok(mark,kind);assert.match(mark,/pickable/)
      assert.match(mark,/stroke="transparent"/);assert.match(mark,/stroke-width="8"/);assert.match(mark,/fill="none"/)
      assert.equal(mark.includes('<polygon'),kind==='arrow')
    }
    if(kind==='ellipse' || kind==='rectangle'){
      draw.fill='#d0baba'
      assert.match(expanded(detail),/fill="#d0baba"/)
    }
  }
})

test('return from the native Image chooser preserves its mounted picker and pending validation',async()=>{
  const editor=readFileSync(new URL('../src/FocusEditor.svelte',import.meta.url),'utf8')
  const project=readFileSync(new URL('../src/ProjectFocuses.svelte',import.meta.url),'utf8')
  const environment=readFileSync(new URL('../src/ProjectEnvironment.svelte',import.meta.url),'utf8')
  assert.match(editor,/<svelte:window onblur=\{\(\)=>stopPan\(true\)\}/)
  assert.match(editor,/function stopPan\(keepImagePicker=false\)\{[^}]*?visualPlane\?\.cancel\(\)[^}]*?stopGrip\(\)[^}]*?stopPlacement\(keepImagePicker && placing && adding==='wb06.image' && !overlay\)/)
  assert.match(editor,/function stopPlacement\(armed=false\)\{[^}]*?placePress=undefined[^}]*?placing=armed[^}]*?placeAt=undefined[^}]*?releasePointerCapture\(id\)/)
  assert.match(editor,/\{#if placing && adding==='wb06.image'\}<ImagePicker/)
  assert.match(project,/function enterOverlay\(\)\{editorView\?\.interruptCompletion\(\);stopEditorPan\(\)\}/)
  assert.match(project,/function stopEditorPan\(\)\{editorView\?\.stopPan\(\)/)
  assert.match(environment,/function refocus\(\)\{previews.evictUnused\(\);refreshSources\(\)\}/)
  assert.match(environment,/addEventListener\('focus',refocus\)/)

  const {ImagePreviews}=await import('../src/image-previews.ts')
  let finish,loads=0,closed=0
  const cache=new ImagePreviews(async(id,signal)=>{
    loads++
    if(loads===1)await new Promise(resolve=>{finish=resolve})
    signal.throwIfAborted()
    return {blob:new Blob(),width:600,height:400}
  },async()=>({width:60,height:40,close:()=>closed++}))
  const chosen=cache.acquire('chosen-file',1)
  await Promise.resolve()
  cache.evictUnused()
  finish()
  const preview=await chosen.ready
  assert.deepEqual([preview.width,preview.height],[600,400])
  const same=cache.acquire('chosen-file',1)
  assert.equal(await same.ready,preview)
  same.release();chosen.release()
  cache.evictUnused()
  assert.equal(closed,1)
  const checkedAgain=cache.acquire('chosen-file',1)
  await checkedAgain.ready;checkedAgain.release();cache.clear()
  assert.equal(loads,2)
})

test('Workspace drawing uses one camera transform at scroll origin, after rebasing and at both hard boundaries',async()=>{
  const {inkPoint,inkLeft,inkVisible,BoardStroke}=await import('../src/workspace-ink.ts')
  const {newDraw}=await import('../src/visual-geometry.ts')
  const {scrollWindow,maxOrigin}=await import('../src/viewport.ts')
  for(const x of [0,468,2**32+600,maxOrigin])for(const scale of [.625,1.75]){
    const p={...scrollWindow(x,scale,800),width:800,scale},y=38,top=61,left=190
    const first=inkPoint({x:left+10,y:top+30},{left,top:top-y*scale},p)
    const last=inkPoint({x:left+130,y:top+80},{left,top:top-y*scale},p)
    assert.ok(Math.abs(first.x-(x+10/scale))<.0005);assert.ok(Math.abs(first.y-(y+30/scale))<1e-10)
    assert.ok(Math.abs(inkLeft(first.x,p)-10)<.0005)
    const capture=new BoardStroke(7,9,newDraw('line'),first)
    assert.equal(capture.update(11,last),undefined)
    const mark=capture.update(7,last)
    assert.ok(inkVisible(mark,p))
    for(const [i,point] of [first,last].entries()){
      assert.ok(Math.abs(mark.rect.x+mark.draw.points[i].x*mark.rect.width-point.x)<.0005)
      assert.ok(Math.abs(mark.rect.y+mark.draw.points[i].y*mark.rect.height-point.y)<1e-8)
    }
  }
  const start={x:Number.MAX_SAFE_INTEGER,y:1080}
  for(const end of [start,{x:start.x,y:1070},{x:start.x-300,y:1080}]){
    const mark=new BoardStroke(1,1,newDraw('freehand'),start).update(1,end)
    assert.ok(mark.rect.x+mark.rect.width<=Number.MAX_SAFE_INTEGER && mark.rect.y+mark.rect.height<=1080)
    assert.deepEqual(mark.draw.points[0],{x:1,y:1})
  }
})

test('Workspace eraser sweeps entire segments, recognizes arrowheads and fills, and passes through hollow shapes',async()=>{
  const {EraserSweep,eraseHit}=await import('../src/workspace-ink.ts')
  const {newDraw}=await import('../src/visual-geometry.ts')
  const shape=(kind,fill='')=>({rect:{x:100,y:100,width:100,height:100},draw:{...newDraw(kind),width:2,fill}})
  const p=(x,y)=>({x,y})
  for(const kind of ['rectangle','ellipse']){
    assert.equal(eraseHit(shape(kind),p(135,135),p(165,160),2),false)
    assert.equal(eraseHit(shape(kind,'#abcdef'),p(135,135),p(165,160),2),true)
    assert.equal(eraseHit(shape(kind),p(70,150),p(230,150),2),true)
    assert.equal(eraseHit(shape(kind),p(150,96),p(165,96),2),false)
    assert.equal(eraseHit(shape(kind),p(150,98),p(165,98),2),true)
  }
  const arrow={rect:{x:0,y:45,width:100,height:10},draw:{...newDraw('arrow'),points:[p(0,.5),p(1,.5)],width:8}}
  assert.ok(eraseHit(arrow,p(70,62),p(72,62),1))
  assert.equal(eraseHit({...arrow,draw:{...arrow.draw,kind:'line'}},p(70,62),p(72,62),1),false)
  const diagonal={rect:{x:0,y:0,width:100,height:100},draw:{...newDraw('freehand'),points:[p(0,0),p(.5,.2),p(1,1)]}}
  assert.equal(eraseHit(diagonal,p(10,65),p(10,85),2),false)
  assert.equal(eraseHit(diagonal,p(50,0),p(50,80),1),true)
  const entries=[{...arrow,id:'arrow'},{...diagonal,id:'path'}]
  const sweep=new EraserSweep(entries,p(50,2),2)
  sweep.update(p(50,90));sweep.update(p(50,0))
  assert.deepEqual(sweep.command(),{action:'erase',ids:['arrow','path']})
  const overflow=new EraserSweep(Array.from({length:257},(_,i)=>({...arrow,id:String(i)})),p(50,50),2)
  assert.equal(overflow.overflow,true);assert.equal(overflow.command(),undefined)
})

test('Workspace annotation requests serialize gestures, recover an ambiguous write and isolate retired owners',async()=>{
  const {InkSession,inkLayer}=await projectComponents()
  const {newDraw}=await import('../src/visual-geometry.ts')
  const scope=focusFixture.scope
  const mark={id:'workspace-mark',rect:{x:200,y:50,width:60,height:50},draw:{...newDraw('ellipse'),fill:'#D04020'}}
  let native={workspaceId:scope.workspaceId,revision:1,entries:[],canUndo:false,canRedo:false}
  let release,reads=0,sent=0,stale=true,readFails=false
  const session=new InkSession(scope,assert.fail,{
    read:async()=>{reads++;if(readFails)throw Error();return native},
    change:async(owner,revision,action)=>{
      assert.deepEqual(owner,scope);assert.equal(revision,native.revision);sent++
      if(stale){
        await new Promise(done=>release=done)
        native={...native,revision:revision+1,entries:[mark],canUndo:true}
        stale=false;throw Error('lost reply')
      }
      if(action.action==='undo')native={...native,revision:revision+1,entries:[],canUndo:false,canRedo:true}
      return native
    }
  })
  await session.refresh()
  const pending=session.draw(session.epoch,mark),leaving=session.finish()
  assert.ok(session.busy);assert.equal(session.change(1,{action:'undo'}),undefined)
  release();await pending;assert.equal(await leaving,false);assert.equal(sent,1);assert.equal(reads,2);assert.equal(session.layer.revision,2)
  assert.match(session.notice,/Review the Workspace/);assert.equal(session.draw(session.epoch-1,mark),undefined)
  const p={start:0,offset:0,scale:1,width:500}
  const viewing=inkLayer(session,'freehand',false,p),navigating=inkLayer(session,'navigate',true,p),drawing=inkLayer(session,'freehand',true,p)
  for(const html of [viewing,navigating,drawing])assert.match(html,/<ellipse[^>]*fill="#D04020"/)
  assert.doesNotMatch(viewing,/class="[^"]*\barmed\b/);assert.doesNotMatch(navigating,/class="[^"]*\barmed\b/)
  assert.match(drawing,/class="[^"]*\barmed\b/)
  await session.change(2,{action:'undo'});assert.ok(session.layer.canRedo)
  readFails=true;await session.refresh();assert.equal(session.ready,false);assert.equal(session.draw(session.epoch,mark),undefined)
  session.dispose();readFails=false;await session.refresh();assert.equal(session.ready,false)
})

test('typed whiteboard commands use the selected Workspace scope and independent revision',async t=>{
  const {workspaceInk}=await import('../src/api.ts')
  const scope=focusFixture.scope,calls=[]
  t.mock.method(globalThis,'fetch',async(path,opts)=>{
    calls.push([path,opts.method,JSON.parse(opts.body)])
    return Response.json({workspaceId:scope.workspaceId,revision:5,entries:[],canUndo:false,canRedo:true})
  })
  const old=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=> 'synthetic'}})
  t.after(()=>{if(old)Object.defineProperty(globalThis,'sessionStorage',old);else delete globalThis.sessionStorage})
  await workspaceInk.read(scope)
  const action={action:'erase',ids:['one','two']}
  await workspaceInk.change(scope,4,action)
  assert.deepEqual(calls,[['/api/workspaces/ink','POST',scope],['/api/workspaces/ink','PUT',{...scope,revision:4,...action}]])
})

test('Draw is available before Genesis and after publication and rapid markers drain before departure',async()=>{
  const {InkSession,environment}=await projectComponents()
  const {BoardStroke}=await import('../src/workspace-ink.ts'),{newDraw}=await import('../src/visual-geometry.ts')
  for(const initiated of [true,false]){
    assert.match(environment(1,initiated),/<legend[^>]*>Whiteboard<\/legend>[\s\S]*?<button data-role="ink-draw" aria-pressed="false"[^>]*>Draw<\/button>/)
    const calls=[],replies=[],scope=focusFixture.scope,rows=[]
    const owner=new InkSession(scope,assert.fail,{
      read:async()=>({workspaceId:scope.workspaceId,revision:1,entries:[],canUndo:false,canRedo:false}),
      change:async(selected,revision,op)=>{
        assert.deepEqual(selected,scope)
        assert.equal(op.action,'draw')
        calls.push(revision)
        await new Promise(done=>replies.push(done))
        rows.push({id:'mark-'+revision,rect:op.rect,draw:op.draw})
        return {workspaceId:scope.workspaceId,revision:revision+1,entries:[...rows],canUndo:true,canRedo:false}
      }
    })
    await owner.refresh()
    const epoch=owner.epoch,brush={...newDraw('freehand'),width:7,stroke:'#ac2210'}
    for(let i=0;i<4;i++){
      const gesture=new BoardStroke(10+i,owner.layer.revision,brush,{x:8+i*30,y:16})
      const mark=gesture.update(10+i,{x:24+i*30,y:32})
      owner.draw(epoch,mark)
    }
    assert.deepEqual(calls,[1]);assert.equal(owner.queued.length,4)
    assert.ok(owner.canDraw())
    let departed=false
    const departure=owner.finish().then(ok=>departed=ok)
    for(let i=1;i<=4;i++){
      assert.equal(departed,false)
      assert.equal(calls.length,i)
      replies.shift()()
      await new Promise(resolve=>setImmediate(resolve))
    }
    await departure
    assert.ok(departed);assert.deepEqual(calls,[1,2,3,4]);assert.equal(owner.queued.length,0)
    assert.deepEqual(owner.layer.entries.map(e=>[e.rect.x,e.draw.width,e.draw.stroke]),[8,38,68,98].map(x=>[x,7,'#ac2210']))
  }
})

test('a stalled write holds 32 marks intact, reports backpressure and resumes after one acknowledgement',async()=>{
  const {InkSession,whiteboardTools}=await projectComponents(),scope=focusFixture.scope
  const {newDraw}=await import('../src/visual-geometry.ts')
  const calls=[],acks=[]
  const layer=revision=>({workspaceId:scope.workspaceId,entries:[],revision,canUndo:revision>1,canRedo:false})
  const session=new InkSession(scope,assert.fail,{
    read:async()=>layer(1),
    change:async(_scope,revision,mark)=>{
      calls.push(mark.rect.x);await new Promise(done=>acks.push(done));return layer(revision+1)
    }
  })
  const mark=x=>({draw:{...newDraw('line'),points:[{x:0,y:0},{x:1,y:1}]},rect:{x,y:6,width:10,height:4}})
  await session.refresh()
  for(let i=0;i<32;i++)assert.ok(session.draw(session.epoch,mark(i)))
  assert.deepEqual(calls,[0]);assert.equal(session.canDraw(),false)
  assert.match(whiteboardTools(session),/role="status"[^>]*>Saving drawings…/)
  assert.equal(session.draw(session.epoch,mark(32)),undefined)
  const sequence=Array.from({length:32},(_,i)=>i)
  assert.deepEqual(session.queued.map(m=>m.rect.x),sequence)
  acks.shift()();await new Promise(resolve=>setImmediate(resolve))
  assert.equal(session.canDraw(),true);assert.doesNotMatch(whiteboardTools(session),/Saving drawings…/)
  assert.ok(session.draw(session.epoch,mark(33)))
  assert.deepEqual(session.queued.map(m=>m.rect.x),[...sequence.slice(1),33])
  const close=session.finish()
  for(let i=0;i<32;i++){acks.shift()();await new Promise(resolve=>setImmediate(resolve))}
  assert.ok(await close);assert.deepEqual(calls,[...sequence,33])
  assert.equal(session.queued.length,0);assert.ok(session.canDraw())
})

test('capacity, oversized gestures, stale revisions and ambiguous replies offer distinct recovery after reading the layer',async()=>{
  const {InkSession,ExpandedReadError}=await projectComponents(),scope=focusFixture.scope
  for(const [status,code,notice] of [
    [413,'annotation_capacity',/capacity reached.*Erase unused marks or shorten the stroke/],
    [413,'too_large',/gesture is too large.*shorter gesture/],
    [409,'conflict',/drawings changed.*Review them/],
    [503,'service_unavailable',/save could not be confirmed/]
  ]){
    let reads=0,writes=0
    const session=new InkSession(scope,assert.fail,{
      read:async()=>({workspaceId:scope.workspaceId,revision:++reads,entries:[],canUndo:true,canRedo:false}),
      change:async()=>{writes++;throw new ExpandedReadError(status,code)}
    })
    await session.refresh()
    assert.equal(await session.change(1,{action:'undo'}),false)
    assert.equal(writes,1);assert.equal(reads,2);assert.equal(session.layer.revision,2);assert.equal(session.ready,true)
    assert.match(session.notice,notice);assert.match(session.notice,/Drawings reloaded/)
  }
})

import {editorDraft,reviewEditor,editorDirty,reconcileEditor} from '../src/work-draft.ts'
import {sheetLayout,readWindow,cellTSV,pasteExternal,columnName,scalarText,validSheetSize,pasteRows,updateCells} from '../src/sheet-grid.ts'
import {chartIssue,newChart} from '../src/calculation-draft.ts'
import {previewSeries} from '../src/chart-preview.ts'
import {plotChart} from '../src/chart-plot.ts'
import {sheetPage,patchSheet,saveChart,chartProjection} from '../src/api.ts'

const calculationFixture=JSON.parse(readFileSync(new URL('../../docs/contracts/fixtures/slice-g.json',import.meta.url)))
function calculationRows(){
  const record=focusFixture.detail.elements[0]
  const sheet={...record,id:'s1',type:'wb05.spreadsheet',sheet:{
    rows:Array.from({length:40},(_,i)=>({id:'r'+i,size:24})),columns:Array.from({length:20},(_,i)=>({id:'c'+i,size:96}))
  }}
  const chart={...record,id:'chart',type:'wb02.chart',chart:calculationFixture.manualChart}
  return {sheet,chart,focus:sheet.focusId}
}

test('paged reads address stable axes after structural changes without reading a bounding box',async()=>{
  const {sheet}=calculationRows(),base=sheet.sheet
  assert.ok(validSheetSize(4096,256));assert.equal(columnName(255),'IV');assert.ok(!validSheetSize(4097,1))
  const edited=sheetLayout(base,[{axis:'row',action:'move',id:'r39',index:1},{axis:'column',action:'insert',id:'new',index:0},{axis:'row',action:'resize',id:'r39',size:72},{axis:'row',action:'delete',id:'r0'}])
  assert.deepEqual(edited.rows[0],{id:'r39',size:72});assert.equal(base.rows[39].size,24)
  const ranges=[]
  const page=await readWindow(base,{rows:edited.rows.slice(0,2),columns:edited.columns.slice(0,2)},7,async(r,c,h,w)=>{
    ranges.push([r,c,h,w])
    return {revision:7,cells:[{rowId:'r'+r,columnId:'c'+c,input:'=A2',value:{kind:'error',text:'#CYCLE!'}}]}
  })
  assert.deepEqual(ranges,[[1,0,1,1],[39,0,1,1]])
  assert.equal(scalarText(page.get('r39/c0').value),'#CYCLE!')
  assert.equal(scalarText({kind:'number'},{number:'fixed2'}),'0.00')
  assert.equal(scalarText({kind:'boolean'}),'FALSE')
  await assert.rejects(readWindow(base,base,6,async()=>({revision:7,cells:[]})),/changed/)
})

test('TSV batches retain literal input, empty values and bounds, explicit formats and native formula bindings',()=>{
  const literal="'=SUM(A1:A2)"
  assert.deepEqual(pasteRows([cellTSV('a\tb'),cellTSV('x\n"y"')].join('\t')),[['a\tb','x\n"y"']])
  assert.deepEqual(pasteRows(literal+'\t0\r\nRATE\t'),[[literal,'0'],['RATE','']])
  assert.throws(()=>pasteRows('\t'.repeat(4096)),/4,096/)
  assert.throws(()=>pasteRows('x'.repeat(1024*1024+1)),/MiB/)
  const formula={rowId:'r1',columnId:'c1',...calculationFixture.formula,format:{italic:true}}
  const old={axes:[],cells:[formula]}
  const next=updateCells(old,[{...formula,format:{bold:true}}])
  assert.equal(next.cells.length,1);assert.equal(next.cells[0].input,formula.input)
  assert.deepEqual(next.cells[0].sources,formula.sources);assert.deepEqual(old.cells[0].format,{italic:true})
  assert.throws(()=>updateCells(old,Array.from({length:4096},(_,i)=>({rowId:'r'+i,columnId:'c0',input:''}))),/4,096/)
  assert.deepEqual(old.cells,[formula])
})

test('Spreadsheet patches survive same-revision refresh and prevent replay of stale structural or copied work',()=>{
  const {sheet,chart,focus}=calculationRows()
  const d=editorDraft(focus,sheet)
  d.patch.cells=[{rowId:'r0',columnId:'c0',input:'=RATE',sources:calculationFixture.formula.sources}]
  const detail={...focusFixture.detail,elements:[sheet,chart]}
  assert.equal(reconcileEditor(d,detail),d)
  const newer={...sheet,contentRevision:sheet.contentRevision+1}
  const conflict=reconcileEditor(d,{...detail,elements:[newer]})
  assert.equal(conflict.conflict.revision,newer.contentRevision)
  assert.deepEqual(reviewEditor(conflict,true).patch.cells,d.patch.cells)
  assert.equal(editorDirty(reviewEditor(conflict,false)),false)
  for(const changes of [{axes:[{axis:'row',action:'delete',id:'r0'}]},{copies:[{sourceRow:'r0',sourceColumn:'c0',rowId:'r1',columnId:'c1'}]}]){
    const risky={...conflict,patch:{...conflict.patch,...changes}}
    assert.equal(reviewEditor(risky,true),risky)
  }
  assert.equal(reconcileEditor(d,{...detail,elements:[chart]}).missing,true)
  const cd=editorDraft(focus,chart)
  cd.chart.series[0].points[0].y=11
  assert.equal(chart.chart.series[0].points[0].y,2)
  assert.equal(editorDirty(cd),true);assert.equal(editorDirty(reviewEditor(cd,false)),false)
})

test('Chart preview reads calculated cells by stable vertical range, preserves zero, gaps, source identity and order',async()=>{
  const {sheet}=calculationRows(),r=sheet.contentRevision
  const rate={id:'rate',kind:'attribute',parentId:'e',name:'Rate',valueType:'decimal',value:'2e1'}
  const entity={id:'e',kind:'entity',alias:'Live',name:'Entity'}
  const chart={...newChart(),series:[
    {label:'Calculated',color:'#123456',source:{kind:'sheet',elementId:sheet.id,rowId:'r1',endRowId:'r2',columnId:'c3'},categoryColumnId:'c0'},
    {label:'Rates',color:'#234567',entities:[{kind:'entity',entityId:'e',attributeId:'rate'},{kind:'entity',entityId:'foreign',attributeId:'rate'}]}]}
  const requests=[]
  const read=async(id,first,c,height)=>{
    requests.push([id,first,c,height])
    return {revision:r,cells:[1,2].map(i=>({rowId:'r'+i,columnId:'c'+c,value:c===0?{kind:'text',text:'Category '+i}:i===1?{kind:'number',number:0}:{kind:'error',text:'#CYCLE!'}}))}
  }
  const p=await previewSeries(chart,[sheet],[entity,rate],read)
  assert.deepEqual(requests,[[sheet.id,1,3,2],[sheet.id,1,0,2]])
  assert.equal(p.series[0].points[0].y,0);assert.equal(p.series[0].points[0].label,'Category 1')
  assert.equal(p.series[0].points[1].status,'#CYCLE!')
  assert.equal(p.series[1].points[0].y,20);assert.equal(p.series[1].points[0].label,'Live · Rate')
  assert.equal(p.series[1].points[1].y,undefined)
  const lost=await previewSeries(chart,[],[],assert.fail)
  assert.equal(lost.series[0].points[0].status,'missing')
  assert.equal(chart.series[0].source.elementId,sheet.id)
})

test('live Table Chart uses saved sort and filter and never writes a source',async()=>{
  const {sheet}=calculationRows()
  const table={...sheet,id:'t',type:'wb03.table',structured:{title:'Numbers',columns:[{id:'n',type:'decimal',name:'Number'},{id:'l',type:'text',name:'Label'}],
    rows:[['show one','1'],['hidden','9'],['show ten','10']].map(([l,n],i)=>({id:String(i),cells:{l,n}})),
    sort:{columnId:'n',descending:true},filter:{columnId:'l',text:'show'}}}
  const series={label:'Live',color:'#112233',source:{kind:'table',elementId:'t',columnId:'n'},categoryColumnId:'l'}
  const result=await previewSeries({...newChart(),series:[series]},[table],[],assert.fail)
  assert.deepEqual(result.series[0].points.map(p=>[p.label,p.y]),[['show ten',10],['show one',1]])
  assert.deepEqual(table.structured.rows.map(r=>r.id),['0','1','2'])
})

test('all four chart renderers preserve data gaps, finite coordinates, literal labels and the pre-render point cap',async()=>{
  const render=await projectComponents()
  for(const type of ['bar','line','pie','scatter']){
    const chart={...calculationFixture.manualChart,type,title:'<script>alert</script>'}
    const projection={revision:4,series:[{label:'Hours',points:[{label:'Zero',x:1,y:0,status:'ok'},{label:'Gap',status:'missing'},{label:'Later',x:3,y:7,status:'ok'}]}]}
    const html=render.chartPlot(chart,projection)
    assert.match(html,/Chart values/);assert.match(html,/missing/);assert.match(html,/&lt;script>/)
    assert.doesNotMatch(html,/<script>alert|NaN|Infinity/)
    assert.match(html,type==='bar'?/<rect /:type==='scatter'?/<circle /:/<path /)
    assert.ok(plotChart(chart,{revision:4,series:[{label:'over',points:Array(4097).fill(projection.series[0].points[0])}]}).error)
  }
  assert.match(chartIssue(newChart(),true),/Add chart data/)
  assert.equal(chartIssue(newChart()),'')
  assert.match(chartIssue({...calculationFixture.manualChart,type:'scatter'}),/finite/)
})

test('all nine Workbenches are offered at Genesis, both calculated Elements use the shared spatial presentations and scoped draft guard',async()=>{
  const render=await projectComponents(),{sheet,chart}=calculationRows()
  const detail={...focusFixture.detail,elements:[sheet,chart]}
  const sheetForm=render.genesisForm('',false,'wb05.spreadsheet')
  assert.match(sheetForm,/Spreadsheet size/);assert.match(sheetForm,/max="4096"/)
  assert.match(render.genesisForm('',false,'wb02.chart'),/Manual data/)
  const command=createFocusAttempt('receipt',9,'',{x:0,y:0},'wb05.spreadsheet',100,12).command
  assert.deepEqual([command.rowCount,command.columnCount],[100,12])
  const manual=structuredClone(calculationFixture.manualChart)
  const genesis=createFocusAttempt('receipt',9,'',{x:0,y:0},'wb02.chart',2,2,undefined,manual)
  manual.series[0].points[0].y=514
  assert.equal(genesis.command.chart.series[0].points[0].y,2)
  for(const html of [render.card(detail,false),render.expanded(detail)]){
    assert.match(html,/Spreadsheet/);assert.match(html,/Hours/)
    assert.doesNotMatch(html,/Formula line|Add series|Cell and grid options/)
  }
  const sheetEditor=render.editor(detail,focusFixture.scope,false,[],sheet.id)
  assert.match(sheetEditor,/Formula line/);assert.match(sheetEditor,/Cell A1/);assert.match(sheetEditor,/Link formula source/)
  const chartEditor=render.editor(detail,focusFixture.scope,false,[],chart.id)
  assert.match(chartEditor,/Link series/);assert.match(chartEditor,/Manual data/)
})

test('calculation adapters send the active Workspace and current content revision and keep copied and literal inputs distinct',async t=>{
  const {sheet,chart,focus}=calculationRows(),scope=focusFixture.scope
  const calls=[]
  const prev=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=> 'temporary'}})
  t.after(()=>{if(prev)Object.defineProperty(globalThis,'sessionStorage',prev);else delete globalThis.sessionStorage})
  t.mock.method(globalThis,'fetch',async(path,init)=>{calls.push([path,JSON.parse(init.body)]);return Response.json({})})
  const patch={cells:[{rowId:'r0',columnId:'c0',input:"'=1"}],axes:[],copies:[{rowId:'r1',columnId:'c1',sourceRow:'r0',sourceColumn:'c0'}]}
  await sheetPage(scope,focus,sheet.id,1,3,8,4);await patchSheet(scope,focus,sheet.id,2,patch)
  await saveChart(scope,focus,chart.id,7,chart.chart);await chartProjection(scope,focus,chart.id)
  assert.deepEqual(calls.map(c=>c[0]),['sheet-page','sheet','chart','chart-projection'].map(p=>'/api/v1/focus/'+p))
  for(const [,body] of calls)for(const [k,v] of Object.entries(scope))assert.equal(body[k],v)
  assert.deepEqual(calls[1][1].patch,patch);assert.equal(calls[1][1].contentRevision,2);assert.equal(calls[2][1].contentRevision,7)
})

test('live scatter requires paired numeric X and Y; numeric-looking text, blank axes and lost attribute IDs keep their own statuses',async()=>{
  const {sheet}=calculationRows()
  const entity={id:'e',kind:'entity',name:'Owner'}
  const attr=(id,valueType,value)=>({id,kind:'attribute',parentId:'e',name:id,valueType,value})
  const binding=attributeId=>({kind:'entity',entityId:'e',attributeId})
  const catalog=[entity,attr('rate','decimal','-4'),attr('count','integer','0'),attr('label','text','12')]
  async function project(series,rows=[],read=assert.fail){return previewSeries({...newChart(),type:'scatter',series:[{label:'Paired',color:'#123456',...series}]},rows,catalog,read)}
  const missing=await project({entities:[binding('count')]})
  assert.equal(missing.error,'empty');assert.deepEqual(missing.series[0].points,[{label:'Owner · count',y:0,status:'missing_x'}])
  const paired=await project({entities:[binding('count'),binding('label')],xEntities:[binding('rate'),binding('rate')]})
  assert.deepEqual(paired.series[0].points,[{label:'Owner · count',x:-4,y:0,status:'available'},{label:'Owner · label',x:-4,status:'text'}])
  const lost=await project({entities:[binding('count')],xEntities:[binding('deleted')]})
  assert.equal(lost.series[0].points[0].status,'missing_x')
  const table={...sheet,id:'table',type:'wb03.table',structured:{title:'T',columns:[{id:'n',type:'decimal',name:'Y'},{id:'s',type:'text',name:'Label'}],rows:[{id:'r',name:'Named row',cells:{n:'0',s:'12'}}]}}
  const source={kind:'table',elementId:'table',columnId:'n'}
  assert.deepEqual((await project({source},[table])).series[0].points,[{label:'Named row',y:0,status:'missing_x'}])
  assert.deepEqual((await project({source,categoryColumnId:'s'},[table])).series[0].points,[{label:'Named row',y:0,status:'missing_x'}])
  assert.deepEqual((await project({source,categoryColumnId:'n'},[table])).series[0].points,[{label:'Named row',x:0,y:0,status:'available'}])
  const nonnumeric=await project({source:{...source,columnId:'s'},categoryColumnId:'n'},[table])
  assert.equal(nonnumeric.series[0].points[0].status,'text')
  const linked={kind:'sheet',elementId:sheet.id,rowId:'r1',columnId:'c1'}
  const read=async(id,r,c)=>({revision:sheet.contentRevision,projectionRevision:17,cells:[{rowId:'r1',value:c===1?{kind:'number',number:0}:{kind:'text',text:'12'}}]})
  assert.deepEqual((await project({source:linked},[sheet],read)).series[0].points,[{label:'2',y:0,status:'missing_x'}])
  assert.deepEqual((await project({source:linked,categoryColumnId:'c2'},[sheet],read)).series[0].points,[{label:'2',y:0,status:'missing_x'}])
})

test('Core limits and projection epochs prevent invalid aggregate patches and mixed-generation previews',async()=>{
  const {sheet}=calculationRows(),base=sheet.sheet
  let epoch=1
  await assert.rejects(readWindow(base,{rows:[base.rows[0],base.rows[3]],columns:[base.columns[0]]},7,async()=>({revision:7,projectionRevision:epoch++,cells:[]})),/source changed/)
  const src={kind:'sheet',elementId:sheet.id,rowId:'r0',columnId:'c1',endRowId:'r1',endColumnId:'c1'}
  await assert.rejects(previewSeries({...newChart(),series:[{source:src,categoryColumnId:'c2'}]},[sheet],[],
    async()=>({revision:sheet.contentRevision,projectionRevision:epoch++,cells:[]})),/Source values changed/)
  const copies=Array.from({length:4096},(_,i)=>({sourceRow:'r0',sourceColumn:'c0',rowId:'r'+i,columnId:'c1'}))
  const patch={cells:[],axes:[],copies}
  assert.throws(()=>updateCells(patch,[{rowId:'r0',columnId:'c2',input:'1'}]),/4,096/)
  const changed=updateCells(patch,[{rowId:'r0',columnId:'c1',input:'literal'}])
  assert.equal(changed.copies.length,4095);assert.equal(patch.copies.length,4096)
  assert.throws(()=>updateCells(patch,[{rowId:'r0',columnId:'c1',input:'é'.repeat(2049)}]),/UTF-8/)
  const oversized={...newChart(),title:'é'.repeat(161)}
  assert.match(chartIssue(oversized),/320 UTF-8 bytes/)
})

test('maximum chart has a bounded, paged accessible data table and retains all plotted values',async()=>{
  const rendered=await projectComponents(),chart={...newChart(),series:[{label:'Measured',color:'#111111'}]}
  const p={revision:1,series:[{label:'Measured',points:Array.from({length:4096},(_,i)=>({label:String(i+1),y:i,status:'available'}))}]}
  const html=rendered.chartPlot(chart,p)
  assert.match(html,/1–64 of 4096/);assert.match(html,/Next values/);assert.equal((html.match(/<tr>/g) ?? []).length,65)
  assert.equal((html.match(/<rect /g) ?? []).length,4096)
})

test('external cell paste preserves formula-looking and apostrophe-prefixed text, while internal copies keep native translation',()=>{
  const values=["=SUM(A1:A2)","'=A1","''literal","'","0","", "plain"]
  const base={cells:[],axes:[],copies:[{sourceRow:'first',sourceColumn:'a',rowId:'second',columnId:'a'}]}
  const row={id:'first',size:20},columns=values.map((_,i)=>({id:String(i),size:96}))
  const patch=pasteExternal(base,[values],[row],columns,new Map([['first/0',{format:{bold:true}}]]))
  assert.deepEqual(patch.cells.map(c=>c.input),["'=SUM(A1:A2)","''=A1","'''literal","''","0","","plain"])
  assert.deepEqual(patch.cells[0].format,{bold:true})
  assert.deepEqual(patch.copies,base.copies)
  assert.equal(base.cells.length,0)
})

test('cross-tab composition refresh discards superseded details, keeps selection and reconciles the editable draft by identity',async()=>{
  const {readFocusSnapshot,ExpandedSession}=await projectComponents()
  const {sheet,chart,focus}=calculationRows(),scope=focusFixture.scope
  const initial={...focusFixture.detail,elements:[sheet,chart]}
  const updated={...initial,elements:[chart,{...sheet,contentRevision:sheet.contentRevision+1}]}
  const viewer=new ExpandedSession(initial,sheet.id)
  const draft=editorDraft(focus,sheet)
  draft.patch.cells=[{rowId:'r0',columnId:'c0',input:'=RATE',sources:calculationFixture.formula.sources}]
  let generation=0,owner=scope.workspaceId,release,started
  const waiting=new Promise(resolve=>{started=resolve})
  const list={workspaceId:scope.workspaceId,compositionRevision:1,entries:[initial.focus]}
  function read(details){
    const serial=++generation
    return readFocusSnapshot({composition:async s=>{assert.deepEqual(s,scope);return list},detail:details},scope,()=>serial===generation && owner===scope.workspaceId)
  }
  const old=read(async()=>{started();return new Promise(resolve=>{release=resolve})})
  await waiting
  const fresh=await read(async()=>updated)
  viewer.accept(fresh.rows[0])
  const reconciled=reconcileEditor(draft,fresh.rows[0])
  assert.equal(viewer.selectedElementId,sheet.id)
  assert.equal(reconciled.elementId,sheet.id)
  assert.equal(reconciled.conflict.revision,sheet.contentRevision+1)
  assert.deepEqual(reconciled.patch.cells,draft.patch.cells)
  release(initial)
  assert.equal(await old,undefined)
  const retired=read(async()=>initial)
  owner='retired'
  assert.equal(await retired,undefined)
  const env=readFileSync(new URL('../src/ProjectEnvironment.svelte',import.meta.url),'utf8')
  assert.match(env,/addEventListener\('portfolio-composition-changed',compositionChanged\)/)
  assert.match(env,/removeEventListener\('portfolio-composition-changed',compositionChanged\)/)
  assert.match(env,/function compositionChanged\(\)\{\s*calculationEpoch\+\+\s*void focuses\?\.refreshCommitted\(\)\s*\}/)
})

import {SheetClipboard} from '../src/sheet-clipboard.ts'
test('same-Focus editors share an opaque range token and send scoped native copy preconditions',()=>{
  const clipboard=new SheetClipboard(),{sheet}=calculationRows(),peer={...sheet,id:'peer',contentRevision:34}
  const elements=[sheet,peer],empty={axes:[],cells:[]}
  const token=clipboard.remember('profile',sheet,['r0','r1'],['c1','c2'])
  assert.match(token,/^[0-9a-f-]{36}$/);assert.ok(!token.includes(sheet.id))
  const pasted=clipboard.paste(token,'profile',peer,elements,peer.sheet,3,4,empty)
  assert.deepEqual(pasted.copies,[0,1].flatMap(i=>[0,1].map(j=>({
    sourceElementId:sheet.id,sourceRevision:sheet.contentRevision,sourceRow:'r'+i,sourceColumn:'c'+(j+1),rowId:'r'+(i+3),columnId:'c'+(j+4)
  }))))
  assert.deepEqual(empty,{axes:[],cells:[]})
  assert.throws(()=>clipboard.paste(token,'profile',peer,[{...sheet,contentRevision:sheet.contentRevision+1}],peer.sheet,0,0,empty),/changed/)
  assert.throws(()=>clipboard.paste(token,'profile',peer,[],peer.sheet,0,0,empty),/removed/)
  assert.equal(clipboard.paste(token,'different profile',peer,elements,peer.sheet,0,0,empty),undefined)
  assert.equal(clipboard.paste(token,'profile',{...peer,focusId:'other'},elements,peer.sheet,0,0,empty),undefined)
  assert.equal(clipboard.paste('foreign token','profile',peer,elements,peer.sheet,0,0,empty),undefined)
  const local=clipboard.paste(token,'profile',sheet,elements,sheet.sheet,2,2,empty)
  assert.ok(local.copies.every(p=>p.sourceElementId===undefined))
  assert.equal(new SheetClipboard().paste(token,'profile',peer,elements,peer.sheet,0,0,empty),undefined)
})

test('native calculation-limit responses retain the cell patch and give actionable projection feedback',async t=>{
  const {calculationLimit,calculationLimitMessage}=await import('../src/calculation-draft.ts')
  assert.equal(calculationLimit(new RequestError(409,'calculation_budget')),false)
  assert.equal(calculationLimit(new RequestError(422,'another_error')),false)
  const old=Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=> 'test'}})
  t.after(()=>{if(old)Object.defineProperty(globalThis,'sessionStorage',old);else delete globalThis.sessionStorage})
  t.mock.method(globalThis,'fetch',async()=>Response.json({error:'calculation_budget'},{status:422}))
  const {sheet,focus}=calculationRows(),d=editorDraft(focus,sheet)
  d.patch={cells:[{rowId:'r0',columnId:'c0',input:'=SUM(A1:A4000)'}],axes:[{axis:'row',action:'delete',id:'r4'}]}
  const original=structuredClone(d.patch)
  await assert.rejects(patchSheet(focusFixture.scope,focus,sheet.id,d.revision,d.patch),calculationLimit)
  assert.deepEqual(d.patch,original);assert.ok(editorDirty(d))
  const rendered=await projectComponents()
  for(const projection of [{revision:1,error:'budget',series:[]},{revision:1,series:[{label:'Source',points:[{label:'One',status:'budget'}]}]}]){
    const html=rendered.chartPlot(newChart(),projection)
    assert.ok(html.includes(calculationLimitMessage))
    assert.match(html,/Narrow the range.*fewer changes.*reduce formula dependencies/)
  }
})

test('Sheet and Chart editors disclose retained Entity identities through retirement and catalog failure', async () => {
  const render = await projectComponents()
  const {sheet} = calculationRows()
  const binding = {kind:'entity', entityId:'original-entity', attributeId:'original-attribute'}
  const entity = {kind:'entity', id:binding.entityId, name:'Owner', alias:'Renamed owner'}
  const attribute = {kind:'attribute', id:binding.attributeId, parentId:entity.id, name:'<Rate>', valueType:'decimal'}
  const replacement = {...attribute, id:'replacement'}
  const draft = editorDraft(sheet.focusId, sheet)
  draft.patch.cells = [{rowId:'r0', columnId:'c0', input:'=RATE', sources:{RATE:binding}}]
  const chart = {...newChart(), type:'scatter', series:[{label:'Pair', color:'#123456', entities:[binding], xEntities:[binding]}]}
  for (const [rows, expected] of [
    [[entity, attribute], /Renamed owner · &lt;Rate>/],
    [[entity, replacement], /Missing Entity attribute/],
    [[entity, {...entity, id:'new-owner'}, {...attribute, parentId:'new-owner'}], /Missing Entity attribute/],
    [undefined, /Entity catalog unavailable/],
  ]) {
    const catalog = {all:() => rows, choices:() => rows ?? [], resolved:() => [], observe:() => {}, option:s => s.name}
    const spreadsheet = render.sheetBindings(sheet, draft, catalog)
    const scatter = render.chartBindings(chart, catalog)
    for (const [html, count] of [[spreadsheet, 1], [scatter, 2]]) {
      const outsidePicker = html.replace(/<select\b[^>]*>[\s\S]*?<\/select>/g, '')
      assert.equal(Array.from(outsidePicker.matchAll(new RegExp(expected, 'g'))).length, count)
      if (rows?.includes(attribute)) continue
      assert.equal(html.split('Entity original-entity · Attribute original-attribute').length - 1, count)
    }
    assert.match(spreadsheet, /Remove binding/)
    assert.match(scatter, /Remove attribute/)
  }
})

test('Project editors expose qualified Entity selection on the intended draft and keep View read-only', async () => {
  const render = await projectComponents()
  const detail = mixedDetail()
  const scope = focusFixture.scope
  for (const [elementId, itemId, label] of [
    [detail.elements[0].id, '', 'Insert Entity reference'],
    ['checkpoint', '', 'Add Entity reference'],
    ['list', 'two', 'Add Entity reference'],
  ]) {
    const html = render.editor(detail, scope, false, [], elementId, itemId)
    assert.ok(html.includes(label), elementId)
    if (itemId) assert.match(html, /Add file reference/)
  }
  assert.doesNotMatch(render.card(detail, false), /Add Entity reference|Insert Entity reference/)
  const {sheet, chart} = calculationRows()
  const table = {...detail.elements[0], id:'table', type:'wb03.table', structured:sliceETable()}
  const tableDraft = editorDraft(detail.focus.id, table)
  const cell = render.tableCell(tableDraft, 'a', 'ref', [{id:'entity',status:'missing'}])
  assert.match(cell, /Choose Entity for Entity/)
  assert.match(cell, /Clear reference/)
  assert.match(cell, /Missing/)
  assert.equal(tableDraft.structured.rows[0].cells.ref, 'entity')
  const computational = {...detail, elements:[sheet, chart]}
  assert.match(render.editor(computational, scope, false, [], sheet.id), /Choose Entity/)
  const scatter = render.chartBindings({...chart.chart, type:'scatter'}, {
    all:()=>[], choices:()=>[], resolved:()=>[], observe:()=>{}, option:s=>s.name,
  })
  for (const label of ['Choose X Entity','Choose Y Entity']) assert.ok(scatter.includes(label))
  const genesis = render.genesisForm('', false, 'wb02.chart')
  assert.match(genesis, /Choose Entity/)
  assert.doesNotMatch(genesis, /<form[ >]/)
})

test('qualified Project search sends the authenticated predicate and preserves ambiguous UUID choices', async t => {
  const {searchSources} = await import('../src/api.ts')
  const {search} = JSON.parse(readFileSync(new URL('../../docs/contracts/fixtures/slice-h.json', import.meta.url)))
  const query = {...search, text:'Shared alias'}
  const page = {ambiguous:true, more:false, items:[
    {id:'first', name:'Laboratory', qualifiedId:'north.lab'},
    {id:'second', name:'Laboratory', qualifiedId:'south.lab'},
  ]}
  const previous = Object.getOwnPropertyDescriptor(globalThis,'sessionStorage')
  Object.defineProperty(globalThis,'sessionStorage',{configurable:true,value:{getItem:()=> 'synthetic'}})
  t.after(()=>{if(previous)Object.defineProperty(globalThis,'sessionStorage',previous);else delete globalThis.sessionStorage})
  t.mock.method(globalThis,'fetch',async (path, init) => {
    assert.equal(path,'/api/sources/search')
    assert.equal(init.method,'POST')
    assert.equal(init.headers.get('Authorization'),'Bearer synthetic')
    assert.deepEqual(JSON.parse(init.body),query)
    return Response.json(page)
  })
  assert.deepEqual(await searchSources(query),page)
})

function tabDraftFixture(){
  const uid=n=>'01900000-0000-7000-8000-'+String(n).padStart(12,'0')
  const owner={contextId:'test-tab',profileId:uid(1),generation:'test-generation'}
  const scope={...focusFixture.scope,projectId:uid(2),workspaceId:uid(3)}
  const data=new Map()
  const storage={get length(){return data.size},key:i=>[...data.keys()][i],getItem:k=>data.get(k) ?? null,
    setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)}
  return {uid,owner,scope,storage}
}

test('all nine Workbenches recover only edited fields onto the same identified base',async()=>{
  const {ProjectDraftStore,captureDraft,restoreDraft}=await import('../src/project-drafts.ts')
  const {editorDraft}=await import('../src/work-draft.ts')
  const {newImage,newDraw}=await import('../src/visual-geometry.ts')
  const {uid,owner,scope,storage}=tabDraftFixture()
  const [text,milestone,list]=mixedDetail().elements
  const {sheet,chart}=calculationRows()
  const cases=[
    [text,d=>{d.body='unfinished text'}],[milestone,d=>{d.work.date='2027-04-01'}],
    [list,d=>{d.work.items[0].title='edited item';d.work.items.pop()}],
    [{...text,type:'wb01.kanban',structured:{title:'Board',cards:[]}},d=>{d.structured.title='unfinished'}],
    [{...text,type:'wb03.table',structured:sliceETable()},d=>{delete d.structured.rows[0].cells.n}],
    [{...text,type:'wb04.draw',draw:newDraw('line')},d=>{d.visual.draw.width=9}],
    [{...text,type:'wb06.image',image:newImage(uid(99))},d=>{d.visual.image.opacity=0.25}],
    [chart,d=>{d.chart.title='edited chart'}],[sheet,d=>{d.patch.cells.push({rowId:'r1',columnId:'c1',input:'=1+'})}]
  ]
  for(const [index,[row,edit]] of cases.entries()){
    const target={...row,id:uid(index+10)},fresh=()=>editorDraft(uid(4),target)
    const draft=fresh()
    edit(draft)
    const record=captureDraft(owner,scope,draft)
    new ProjectDraftStore(storage,owner).save(record)
    const reopened=new ProjectDraftStore(storage,owner).list().at(-1)
    const base=fresh()
    assert.deepEqual(JSON.parse(JSON.stringify(restoreDraft(reopened,owner,scope,base))),JSON.parse(JSON.stringify(draft)),target.type)
    assert.deepEqual(base,fresh())
    assert.deepEqual(Object.keys(record).sort(),'version contextId profileId generation projectId workspaceId focusId elementId kind revision edits'.split(' ').sort())
    assert.doesNotMatch(JSON.stringify(record.edits),/savedWork|savedSpans|9007199254740993|Return <binder>/)
  }
  assert.equal(new ProjectDraftStore(storage,owner).list().length,9)
})

test('draft ownership, revision and target mismatches retain input for explicit disposition',async()=>{
  const {ProjectDraftStore,captureDraft,restoreDraft,validOwner}=await import('../src/project-drafts.ts')
  const {editorDraft}=await import('../src/work-draft.ts')
  const {uid,owner,scope,storage}=tabDraftFixture()
  const row={...focusFixture.detail.elements[0],id:uid(5),focusId:uid(4)}
  const base=editorDraft(uid(4),row)
  const record=captureDraft(owner,scope,{...base,body:'new input'})
  const store=new ProjectDraftStore(storage,owner)
  store.save(record)
  for(const mismatch of [{revision:0},{elementId:uid(6)},{focusId:uid(6)},{kind:'wb06.image'},
    {generation:'previous'},{contextId:'other'},{profileId:uid(9)},{workspaceId:uid(8)},{projectId:uid(7)}]){
    assert.throws(()=>restoreDraft({...record,...mismatch},owner,scope,base))
  }
  for(const flags of [{missing:true},{conflict:{}}])assert.throws(()=>restoreDraft(record,owner,scope,{...base,...flags}))
  for(const other of [{...owner,contextId:'other'},{...owner,profileId:uid(9)}])assert.deepEqual(new ProjectDraftStore(storage,other).list(),[])
  assert.equal(validOwner({...owner,generation:1},owner.profileId),false)
  const later=new ProjectDraftStore(storage,{...owner,generation:'later'})
  assert.deepEqual(later.list(),[record])
  assert.throws(()=>later.save(record))
  const newer=captureDraft(owner,scope,{...base,body:'more input'})
  store.save(newer)
  store.remove(record)
  assert.deepEqual(store.list(),[newer])
  assert.throws(()=>store.save(captureDraft(owner,scope,{...base,body:'x'.repeat(262144)})))
  assert.deepEqual(store.list(),[newer])
  assert.throws(()=>restoreDraft({...record,edits:[{path:['body','__proto__','x'],value:'x'}]},owner,scope,base))
  const render=await projectComponents()
  const detail={...focusFixture.detail,focus:{...focusFixture.detail.focus,id:uid(4)},elements:[row]}
  const editor=r=>render.editor(detail,scope,false,[],row.id,'',{owner,records:[r]})
  assert.match(editor(newer),/>Recover draft</)
  assert.doesNotMatch(editor(newer),/<textarea[^>]*>more input</)
  assert.doesNotMatch(editor({...newer,revision:0}),/>Recover draft</)
  assert.match(editor({...newer,revision:0}),/>Discard retained draft</)
  store.remove(newer)
  assert.deepEqual(store.list(),[])
  store.save(record)
  storage.setItem(storage.key(0),'invalid')
  assert.throws(()=>store.list())
  store.clearUnreadable()
  assert.deepEqual(store.list(),[])
})

test('Focus initiation retains its original receipt key, input, placement and base across reload',async()=>{
  const {ProjectDraftStore,genesisMatches,recoverGenesisAttempt}=await import('../src/project-drafts.ts')
  const {newChart}=await import('../src/calculation-draft.ts')
  const {uid,owner,scope,storage}=tabDraftFixture()
  const store=new ProjectDraftStore(storage,owner)
  const input={workspaceId:scope.workspaceId,chart:newChart(),body:'unpublished',initialType:'wb08.text',rowCount:2,columnCount:2,origin:{x:40,y:24}}
  const pending={version:1,...owner,...scope,kind:'genesis',revision:7,input}
  store.save(pending)
  const command=createFocusAttempt(uid(20),7,input.body,input.origin,input.initialType).command
  const sent={...pending,command}
  store.save(sent)
  store.remove(pending)
  const [recovered]=new ProjectDraftStore(storage,owner).list()
  assert.deepEqual(recovered,sent)
  assert.equal(genesisMatches(recovered,owner,scope),true)
  for(const changed of [{workspaceRevision:200},{environmentRevision:200},{workspaceId:uid(12)},{projectId:uid(18)}])
    assert.equal(genesisMatches(recovered,owner,{...scope,...changed}),false)
  for(const changed of [{contextId:'other'},{generation:'other'},{profileId:uid(19)}])
    assert.equal(genesisMatches(recovered,{...owner,...changed},scope),false)
  let writes=0,reads=0
  const receipt={requestId:command.requestId,focusId:uid(21),elementId:uid(22)}
  const api={receipt:async(s,id)=>{reads++;assert.deepEqual(s,scope);assert.equal(id,command.requestId);return receipt},
    genesis:async(s,c)=>{writes++;assert.deepEqual(c,command);return receipt}}
  assert.throws(()=>recoverGenesisAttempt({...recovered,command:{...command,workspaceId:uid(31)}}))
  assert.throws(()=>recoverGenesisAttempt({...recovered,input:{...input,body:'changed'}}))
  assert.deepEqual(await recoverGenesisAttempt(recovered).submit(api,scope),receipt)
  assert.equal(writes,0)
  api.receipt=async()=>{reads++;throw Error('disconnected')}
  await assert.rejects(new GenesisAttempt(recovered.command,true).submit(api,scope))
  assert.equal(writes,0)
  assert.deepEqual(store.list(),[sent])
  api.receipt=async()=>{reads++;throw new RequestError(404,'missing')}
  await new GenesisAttempt(recovered.command,true).submit(api,scope)
  assert.equal(writes,1);assert.equal(reads,3)
  store.remove(recovered)
  assert.deepEqual(store.list(),[])
})

test('Spreadsheet recovery keeps literal input, edit location, controls and uncertain submission apart from calculated pages',async()=>{
  const {ProjectDraftStore,captureDraft,restoreDraft}=await import('../src/project-drafts.ts')
  const {editorDraft,editorDirty}=await import('../src/work-draft.ts')
  const {uid,owner,scope,storage}=tabDraftFixture(),{sheet}=calculationRows()
  const base=editorDraft(uid(4),{...sheet,id:uid(5)})
  const controls={alias:'INCOMPLETE_',size:'',moveTo:'12',rowId:'r30',columnId:'c10'}
  const before={...base,controls}
  assert.equal(editorDirty(before),false)
  assert.deepEqual(restoreDraft(captureDraft(owner,scope,before),owner,scope,base).controls,controls)
  const draft={...before,patch:{axes:[],cells:[{rowId:'r30',columnId:'c10',input:'=INCOMPLETE_+',sources:{INCOMPLETE_:{kind:'entity',entityId:uid(6),attributeId:uid(7)}}}]}}
  const record={...captureDraft(owner,scope,draft),unconfirmed:true}
  const store=new ProjectDraftStore(storage,owner)
  store.save(record)
  const [reopened]=store.list()
  assert.equal(reopened.unconfirmed,true)
  assert.deepEqual(restoreDraft(reopened,owner,scope,base),draft)
  assert.throws(()=>restoreDraft(reopened,owner,scope,{...base,revision:base.revision+1}))
  assert.doesNotMatch(JSON.stringify(reopened),/"sheet":|"value":\{"kind":"number"/)
  store.remove(reopened)
  assert.deepEqual(store.list(),[])
})

test('image context changes fence pending decode, ready leases, queued reads and disposal',async()=>{
  const {ImagePreviews}=await import('../src/image-previews.ts')
  let scope='profile/context/1',start,finish,reads=0
  const started=new Promise(resolve=>start=resolve),closed=[]
  const cache=new ImagePreviews(async()=>({blob:new Blob([String(++reads)]),width:2,height:3}),async blob=>{
    const n=await blob.text()
    if(n==='1'){start();await new Promise(resolve=>finish=resolve)}
    return {width:2,height:3,close:()=>closed.push(n)}
  },1000,()=>scope)
  const pending=cache.acquire('same',5)
  await started
  const queued=cache.acquire('queued')
  scope='profile/context/2'
  const fresh=cache.acquire('same',5)
  assert.equal(pending.current(),false)
  assert.equal(reads,1)
  finish()
  await assert.rejects(pending.ready)
  await assert.rejects(queued.ready)
  await fresh.ready
  assert.equal(reads,2)
  assert.equal(fresh.current(),true)
  assert.deepEqual(closed,['1'])
  cache.clear()
  scope='profile/context/3'
  assert.equal(fresh.current(),false)
  cache.syncOwner()
  assert.deepEqual(closed,['1','2'])
  pending.release();queued.release();fresh.release()
  const final=cache.acquire('same',5);await final.ready
  cache.dispose()
  assert.equal(final.current(),false)
  final.release()
  assert.deepEqual(closed,['1','2','3'])
  await assert.rejects(cache.acquire('late').ready)
  assert.equal(reads,3)
})

test('transfer and partial source selections recover only as input with stable target identities',async()=>{
  const {captureDraft,restoreDraft}=await import('../src/project-drafts.ts')
  const {editorDraft,editorDirty}=await import('../src/work-draft.ts')
  const {owner,scope,uid}=tabDraftFixture()
  const {sheet,chart}=calculationRows()
  const board={...sheet,type:'wb01.kanban',structured:{title:'To do',cards:[{id:uid(8),title:'Review',references:[]}]}}
  delete board.sheet
  for(const [row,controls] of [[board,{cardId:uid(8),destination:uid(9),destinationRevision:25,position:'2'}],
    [sheet,{rowId:'r9',columnId:'c4',source:{kind:'sheet',elementId:uid(7),columnId:'c1',rowId:'r2'}}],
    [chart,{series:1,source:{kind:'entity',entityId:uid(10),xAttributeId:uid(11)}}]]){
    const base=editorDraft(uid(4),{...row,id:uid(6)})
    const draft={...base,controls}
    const record=captureDraft(owner,scope,draft)
    assert.equal(editorDirty(draft),false)
    assert.deepEqual(restoreDraft(record,owner,scope,base).controls,controls)
    assert.throws(()=>restoreDraft(record,owner,scope,{...base,revision:base.revision+1}))
  }
})

test('Draw controls survive before the first mark, and empty Focus placement keeps its own revision',async()=>{
  const {ProjectDraftStore}=await import('../src/project-drafts.ts')
  const {newDraw,makeMark}=await import('../src/visual-geometry.ts')
  const {newChart}=await import('../src/calculation-draft.ts')
  const {owner,scope,uid,storage}=tabDraftFixture()
  const store=new ProjectDraftStore(storage,owner)
  const style={...newDraw('arrow'),width:9,dashed:true},rect={x:12,y:8,width:90,height:40}
  const genesis={...owner,...scope,kind:'genesis',version:1,revision:7,input:{workspaceId:scope.workspaceId,body:'',initialType:'wb04.draw',
    drawStyle:style,chart:newChart(),rowCount:2,columnCount:2}}
  const record={...owner,...scope,version:1,kind:'draw-placement',focusId:uid(5),revision:2,style,rect}
  const other={...record,focusId:uid(6)}
  for(const r of [genesis,record,other])store.save(r)
  const submitted={...record,submitted:makeMark(style,[{x:12,y:8},{x:102,y:48}])}
  store.save(submitted)
  store.remove(record)
  assert.deepEqual(new ProjectDraftStore(storage,owner).list(),[genesis,other,submitted])
  store.remove(submitted)
  assert.deepEqual(store.list(),[genesis,other])
})

test('recovered source rows follow identity and a changed transfer destination requires review',async()=>{
  const {sourceChoice,stagedTransfer}=await projectComponents()
  const {sheet}=calculationRows(),selected={kind:'sheet',elementId:sheet.id,columnId:'c4',rowId:'r12'}
  assert.doesNotMatch(sourceChoice([sheet],selected),/<button[^>]*disabled[^>]*>Use source/)
  const removed={...sheet,sheet:{...sheet.sheet,rows:sheet.sheet.rows.filter(r=>r.id!=='r12')}}
  assert.match(sourceChoice([removed],selected),/<button[^>]*disabled[^>]*>Use source/)
  const {editorDraft}=await import('../src/work-draft.ts')
  const base=focusFixture.detail.elements[0]
  const column={...base,type:'wb01.kanban',structured:{title:'To do',cards:[{id:'card',title:'Review',body:'',references:[]}]}}
  const other={...column,id:'dest',contentRevision:2,structured:{title:'Done',cards:[]}}
  const draft={...editorDraft(base.focusId,column),controls:{cardId:'card',destination:other.id,destinationRevision:2,position:'1'}}
  assert.doesNotMatch(stagedTransfer(draft,[column,other]),/<button[^>]*disabled[^>]*>Move card/)
  const stale=stagedTransfer(draft,[column,{...other,contentRevision:3}])
  assert.match(stale,/Destination changed/)
  assert.match(stale,/<button[^>]*disabled[^>]*>Move card/)
})

test('a disposed Project closes a late decoded image before handing it to a canvas',async()=>{
  const {ImagePreviews}=await import('../src/image-previews.ts')
  let start,finish,closed=0
  const started=new Promise(done=>start=done)
  const cache=new ImagePreviews(async()=>({blob:new Blob(),width:1,height:1}),async()=>{
    start();await new Promise(done=>finish=done)
    return {width:1,height:1,close:()=>closed++}
  })
  const lease=cache.acquire('retired',1)
  await started
  cache.dispose()
  finish()
  await assert.rejects(lease.ready)
  lease.release()
  assert.equal(closed,1)
})

test('Draw recovery in an empty Focus offers revision-matched controls and explicit discard',async()=>{
  const {editor}=await projectComponents()
  const {newDraw}=await import('../src/visual-geometry.ts')
  const {uid,owner,scope}=tabDraftFixture(),focus={...focusFixture.detail.focus,id:uid(4),revision:5}
  const d={...focusFixture.detail,focus,elements:[]}
  const record={...owner,...scope,version:1,kind:'draw-placement',focusId:focus.id,revision:5,
    style:newDraw('ellipse'),rect:{x:0,y:0,width:32,height:40}}
  const render=r=>editor(d,scope,false,[],'','',{owner,records:[],placements:[r]})
  assert.match(render(record),/>Recover Draw controls</)
  const stale=render({...record,revision:4})
  assert.doesNotMatch(stale,/>Recover Draw controls</)
  assert.match(stale,/>Discard Draw placement</)
})

test('LAN HTTP can create native IDs without the secure-context UUID method',async()=>{
  const {browserUUID}=await import('../src/browser-uuid.ts')
  const insecure={getRandomValues:array=>crypto.getRandomValues(array)}
  const ids=new Set(Array.from({length:128},()=>browserUUID(insecure)))
  assert.equal(ids.size,128)
  for(const id of ids)assert.match(id,/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/)
  assert.throws(()=>browserUUID({}),/Secure random/)
})

test('persistent Workbench targets expire independently and a stale editor cannot replace another draft',async()=>{
  const {ProjectDraftStore,captureDraft}=await import('../src/project-drafts.ts')
  const {uid,owner,scope,storage}=tabDraftFixture()
  const store=new ProjectDraftStore(storage,owner,true)
  const row={...focusFixture.detail.elements[0],id:uid(5),focusId:uid(4)}
  const draft=textDraft(uid(4),row)
  const first=captureDraft(owner,scope,{...draft,body:'first'})
  const second={...first,elementId:uid(6)}
  store.save(first,{})
  const firstKey=storage.key(0)
  store.save(second,{})
  const before=storage.getItem(firstKey)
  assert.throws(()=>store.save({...first,unconfirmed:true},{}),/changed/)
  assert.equal(storage.getItem(firstKey),before)
  storage.removeItem(firstKey)
  assert.deepEqual(store.list(),[second])
  assert.throws(()=>store.save(first,{known:first}),/changed/)
})

test('a plain-text-only browser clipboard retains the external Spreadsheet paste path',async()=>{
  const {readSheetToken,writeSheetToken}=await import('../src/sheet-clipboard.ts')
  const data={types:['text/plain'],getData(type){if(type==='text/plain')return '=A1';throw Error('Unsupported format')},
    setData(){throw Error('Unsupported format')}}
  assert.equal(writeSheetToken(data,'local-range'),false)
  assert.equal(readSheetToken(data),'')
  assert.equal(data.getData('text/plain'),'=A1')
})

test('explicit resume accepts only a live Focus in its original client, profile generation and Workspace',async()=>{
  const {resumedFocusId}=await import('../src/project-drafts.ts')
  const {uid,owner,scope}=tabDraftFixture()
  const prior={...owner,...scope,focusId:uid(4)}
  const entries=[{id:prior.focusId,workspaceId:scope.workspaceId}]
  assert.equal(resumedFocusId(prior,owner,scope,entries),prior.focusId)
  for(const field of ['contextId','generation','profileId','workspaceId','projectId','focusId']){
    assert.equal(resumedFocusId({...prior,[field]:'different'},owner,scope,entries),undefined)
  }
  assert.equal(resumedFocusId(prior,owner,scope,[]),undefined)
  assert.equal(resumedFocusId(prior,undefined,scope,entries),undefined)
})

test('retained Project labels survive remount, stale clients cannot overwrite or discard, and unavailable storage blocks saving',async()=>{
  const {ProjectDraftSession}=await projectComponents()
  const {ProjectDraftStore,captureDraft,recoveryDescription}=await import('../src/project-drafts.ts')
  const {uid,owner,scope,storage}=tabDraftFixture()
  const base=textDraft(uid(4),{...focusFixture.detail.elements[0],id:uid(5),focusId:uid(4)})
  const record=captureDraft(owner,scope,{...base,body:'Private input'})
  const labels=()=>({profileName:'Profile',projectName:'Project',workspaceName:'Desk',focusName:'Outline'})
  const open=()=>new ProjectDraftSession(owner,()=>storage,labels)
  const first=open()
  const saved=first.save({...record,unconfirmed:true})
  assert.ok(saved.recoveryLabel.lastActivity)
  assert.match(recoveryDescription(saved),/Profile · Project · Desk · Outline/)
  assert.doesNotMatch(recoveryDescription(saved),/Private input/)
  const second=open()
  assert.deepEqual(second.records[0],saved)
  const changed=second.save({...record,edits:[{path:['body'],value:'Updated'}]})
  assert.equal(first.save({...saved,edits:[]}),false)
  assert.equal(first.discard(saved),false)
  assert.deepEqual(open().records,[changed])
  assert.deepEqual(new ProjectDraftStore(storage,{...owner,contextId:'other'},true).list(),[])
  const unavailable=new ProjectDraftSession(owner,()=>{throw Error('denied')},labels)
  assert.ok(unavailable.notice)
  assert.equal(unavailable.save(record),false)
  assert.ok(second.discard(changed))
  assert.deepEqual(open().records,[])
})
