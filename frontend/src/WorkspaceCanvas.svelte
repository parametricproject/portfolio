<script lang="ts">
  import {onMount,tick,untrack} from 'svelte'
  import WorkspaceInkLayer from './WorkspaceInkLayer.svelte'
  import type {InkSession} from './workspace-ink-session.svelte'
  import type {InkTool} from './workspace-ink'
  import type {DrawContent} from './focus-contract'
  import FocusPlacement from './FocusPlacement.svelte'
  import WorkspaceFocus from './WorkspaceFocus.svelte'
  import {adjacentPlacements,FocusGesture,handledPointerClick,reboundRectangle,type Boundary,type FocusHandle} from './focus-geometry'
  import type {FocusDetail,FocusRecord,LogicalRect} from './focus-contract'
  import {initialFocusPosition,revealFocusView} from './focus-genesis'
  import {RequestError,saveViewport,type Environment,type Viewport} from './api'
  import {canvasHeight,canvasKey,dragView,fitView,maximumScale,minimumScale,rebound,restored,
    scrollWindow,ModeViewport,ViewportWriter,wheelFactor,zoomAt,type Edge,type Pose} from './viewport'

  let {ink,inkTool,inkBrush,inkRadius,inkEnabled,name,viewport,bindings,busy,environment,workspaceId,workspaceRevision,reload,expired,details=[],selectedFocus,selectFocus,focusLocked=true,commitRectangle,openActions,dismissActions,expand,suggest,actionsFor,authoring=true,viewMenu=false,concealed=false}:{
    ink?:InkSession;inkTool:InkTool;inkBrush:DrawContent;inkRadius:number;inkEnabled:boolean
    authoring?:boolean;concealed?:boolean;viewMenu?:boolean;actionsFor?:string;openActions:(id:string,control:HTMLButtonElement)=>void
    dismissActions:()=>void;expand:(id:string)=>void;suggest:(point:{x:number;y:number})=>void
    focusLocked?:boolean; commitRectangle?:(record:FocusRecord,rect:LogicalRect)=>Promise<boolean>
    details?: FocusDetail[]; selectedFocus?:string; selectFocus?:(id:string)=>void
    name:string;viewport:Viewport;bindings:Record<string,string>;busy:boolean
    environment:Environment;workspaceId:string;workspaceRevision:number;reload:()=>Promise<void>;expired:()=>void
  }=$props()
  const initial=untrack(()=>viewport)
  const owner=untrack(()=>({environment:{...environment},workspaceId,workspaceRevision}))
  const writer=new ViewportWriter(initial,view=>saveViewport(owner.environment,owner.workspaceId,owner.workspaceRevision,view))
  const modeViewport=new ModeViewport()
  let view=$state<Pose>(initial),error=$state('')
  let port:HTMLDivElement,track:HTMLDivElement,surface:HTMLDivElement
  let slider=$state<HTMLInputElement>()
  let start=0,placed=0,frame=0,timer:ReturnType<typeof setTimeout>
  let edges=$state<Edge[]>([])
  const captions:Record<Edge,string>={left:'Left edge',right:'Right limit',top:'Top edge',bottom:'Bottom edge',far:'Widest view',near:'Closest view'}
  let drag:{id:number;px:number;py:number}|undefined
  let low=$derived(minimumScale(view.height || canvasHeight))
  let high=$derived(maximumScale(view.height || canvasHeight))
  let level=$derived(Math.round(100*(view.zoom-low)/(high-low)))

  let projection=$state({start:0,scale:initial.zoom,width:0,offset:0})
  export function focusPlacement(){
    if(!port?.clientWidth || !port.clientHeight || error)return
    const pose=restored(view,port.clientHeight)
    return initialFocusPosition(pose,port.clientWidth)
  }
  let inkLayer=$state<WorkspaceInkLayer>()
  function beginInk(){
    if(drag || gesture || frame || busy || error || !view.height)return false
    port.focus({preventScroll:true})
    return true
  }
  let gesture=$state<FocusGesture>()
  let actionButton:HTMLButtonElement|undefined
  let handledPointer:number|undefined
  let releasedPointer:number|undefined
  export function manipulating(){return !!gesture || !!inkLayer?.drawing()}
  let preview=$state<{id:string;rect:LogicalRect}>()
  let focusEdges=$state<Boundary[]>([])
  let focusFrame=0
  let focusTimer:ReturnType<typeof setTimeout>
  let records=$derived(details.map(row=>row.focus))
  let activeRecord=$derived(records.find(record=>record.id===selectedFocus))
  let suggestions=$derived(authoring && activeRecord && !focusLocked && !preview ? adjacentPlacements(activeRecord,records) : [])
  export function revealRectangle(rect:LogicalRect){
    if(!port?.clientWidth || !port.clientHeight || busy || error)throw new Error('Workspace view unavailable')
    if(port.clientHeight!==view.height)measure()
    apply(revealFocusView(view,port.clientWidth,rect))
  }
  function endFeedback(){
    clearTimeout(focusTimer)
    cancelAnimationFrame(focusFrame)
    focusFrame=0
    focusEdges=[]
  }
  function releaseFocus(){
    const active=gesture
    gesture=undefined
    actionButton=undefined
    endFeedback()
    if(active && surface.hasPointerCapture(active.pointer))surface.releasePointerCapture(active.pointer)
    return active
  }
  export function cancelFocus(){
    if(inkLayer?.cancel())return true
    if(!gesture)return false
    gesture.cancel()
    releaseFocus()
    preview=undefined
    return true
  }
  export function beginTask(event:PointerEvent,handle:FocusHandle){
    if(activeRecord)beginFocus(event,activeRecord,handle)
  }
  export async function locateHandle(handle:FocusHandle){
    if(!authoring || !activeRecord || focusLocked)return
    const id=activeRecord.id
    if(error || busy || !port?.clientWidth || !port.clientHeight)return
    revealRectangle(activeRecord.rect)
    await tick()
    surface.querySelector<HTMLElement>('[data-card="'+CSS.escape(id)+'"] [data-handle="'+handle+'"]')?.focus({preventScroll:true})
  }
  function beginFocus(event:PointerEvent,record:FocusRecord,handle:FocusHandle){
    if(!authoring || !event.isPrimary || event.button!==0 || gesture || drag || busy || focusLocked || error || !view.height)return
    event.preventDefault()
    event.stopPropagation()
    settle()
    render(view)
    port.focus({preventScroll:true})
    selectFocus?.(record.id)
    surface.setPointerCapture(event.pointerId)
    const target=event.currentTarget
    actionButton=handle==='move' && target instanceof HTMLButtonElement && target.dataset.focusActions===record.id ? target : undefined
    if(actionButton)handledPointer=event.pointerId
    gesture=new FocusGesture(record,handle,event.pointerId,event.clientX,event.clientY,view.zoom,!!actionButton)
    preview=actionButton ? undefined : {id:record.id,rect:record.rect}
  }
  function updateFocus(event:PointerEvent){
    const active=gesture
    if(!active || active.pointer!==event.pointerId)return
    const pendingClick=active.awaitingClick
    active.update(event.clientX,event.clientY)
    if(active.awaitingClick)return
    if(pendingClick)dismissActions()
    preview={id:active.focus.id,rect:active.rect}
    const changed=active.edges.join()!==focusEdges.join()
    if(!changed)return
    endFeedback()
    focusEdges=active.edges
    focusTimer=setTimeout(()=>{focusEdges=[]},360)
    if(!focusEdges.length || matchMedia('(prefers-reduced-motion: reduce)').matches)return
    const began=performance.now()
    function animate(now:number){
      if(gesture!==active || !active)return
      const t=Math.min(1,(now-began)/200)
      preview={id:active.focus.id,rect:reboundRectangle(active.rect,active.handle,active.edges,6*Math.sin(t*Math.PI)/view.zoom)}
      focusFrame=t<1 ? requestAnimationFrame(animate) : 0
    }
    focusFrame=requestAnimationFrame(animate)
  }
  async function finishFocus(event:PointerEvent){
    if(!gesture || event.pointerId!==gesture.pointer)return
    const control=actionButton,pendingClick=gesture.awaitingClick
    const change=gesture.finish(event.pointerId,event.clientX,event.clientY)
    releaseFocus()
    if(change?.openActions){
      preview=undefined
      if(control?.isConnected)openActions(change.focus.id,control)
      return
    }
    if(pendingClick)dismissActions()
    if(!change){preview=undefined;return}
    preview={id:change.focus.id,rect:change.rect}
    try {await commitRectangle?.(change.focus,change.rect)}
    finally {if(!gesture)preview=undefined}
  }
  function captureEnded(event:PointerEvent){
    if(event.type==='lostpointercapture' && event.target!==surface)return
    if(gesture?.pointer===event.pointerId)cancelFocus()
    if(drag?.id===event.pointerId)drag=undefined
  }
  function pointerEntry(event:PointerEvent){
    releasedPointer=undefined
    if(event.pointerId===handledPointer)handledPointer=undefined
    focusTransfer(event)
  }
  function pointerReleased(event:PointerEvent){releasedPointer=event.pointerId}
  function consumeClick(event:MouseEvent){
    if(!handledPointerClick(handledPointer,event,releasedPointer))return
    handledPointer=undefined
    event.preventDefault()
    event.stopImmediatePropagation()
  }
  function focusTransfer(event:Event){
    if(gesture && event.target instanceof Node && !surface.contains(event.target) && event.target!==port)cancelFocus()
  }
  $effect(()=>{
    const active=gesture
    if(active && (!authoring || focusLocked || busy || selectedFocus!==active.focus.id ||
      details.find(row=>row.focus.id===active.focus.id)?.focus.revision!==active.focus.revision))cancelFocus()
  })
  export function cancelPan(){
    cancelFocus()
    if(drag && surface.hasPointerCapture(drag.id))surface.releasePointerCapture(drag.id)
    drag=undefined
  }
  function render(pose:Pose){
    const window=scrollWindow(pose.x,pose.zoom,port.clientWidth)
    projection={start:window.start,scale:pose.zoom,width:port.clientWidth,offset:window.offset}
    start=window.start
    track.style.width=window.width+'px'
    surface.style.height=canvasHeight*pose.zoom+'px'
    surface.style.transform='translateY('+(-pose.y*pose.zoom)+'px)'
    port.scrollLeft=window.offset
    placed=port.scrollLeft
  }
  function failed(reason:unknown){
    if(reason instanceof RequestError && reason.status===401)expired()
    error='Viewport could not be saved. Reload the saved view to continue.'
  }
  function settle(){
    cancelAnimationFrame(frame)
    frame=0
    clearTimeout(timer)
    edges=[]
  }
  function resist(hit:Edge[]){
    clearTimeout(timer)
    edges=hit
    timer=setTimeout(()=>{edges=[]},360)
    if(frame || matchMedia('(prefers-reduced-motion: reduce)').matches)return
    const began=performance.now()
    function animate(now:number){
      const t=Math.min(1,(now-began)/220)
      render(t===1?view:rebound(view,hit,Math.sin(t*Math.PI)))
      frame=t===1?0:requestAnimationFrame(animate)
    }
    frame=requestAnimationFrame(animate)
  }
  function apply(result:ReturnType<typeof fitView>){
    cancelFocus()
    if(busy || error || !view.height)return
    if(!result.edges.length){
      if(result.pose.x===view.x && result.pose.y===view.y && result.pose.zoom===view.zoom)return
      settle()
    }
    if(result.pose.x!==view.x || result.pose.y!==view.y || result.pose.zoom!==view.zoom)modeViewport.navigated()
    view=result.pose
    render(view)
    if(!modeViewport.temporary)void writer.move(view).catch(failed)
    if(result.edges.length)resist(result.edges)
  }
  export function fitMode(){measure()}
  function measure(source:Pose=view,freshSnapshot=false){
    if(!port?.clientHeight)return
    cancelFocus()
    settle()
    view=modeViewport.fit(source,port.clientHeight,authoring,freshSnapshot)
    render(view)
    if(!error && !modeViewport.temporary)void writer.move(view).catch(failed)
  }
  function readScroll(){
    if(!view.height || port.scrollLeft===placed)return
    apply(fitView((start+port.scrollLeft)/view.zoom,view.y,view.zoom,view.height))
  }
  export async function flush(){
    if(port?.clientHeight && port.clientHeight!==view.height)measure()
    if(port && view.height && !error && port.scrollLeft!==placed){
      modeViewport.navigated()
      view=fitView((start+port.scrollLeft)/view.zoom,view.y,view.zoom,view.height).pose
      await writer.move(view)
    }
    await writer.flush()
  }
  $effect(()=>{
    const snapshot=viewport
    if(writer.adopt(snapshot))untrack(()=>measure(snapshot,true))
  })

  function zoomTo(scale:number,px=port.clientWidth/2,py=port.clientHeight/2){
    apply(zoomAt(view,scale,px,py))
  }
  function wheel(event:WheelEvent){
    if(event.ctrlKey || event.metaKey || event.altKey || !event.deltaY || !view.height)return
    event.preventDefault()
    const rect=port.getBoundingClientRect()
    zoomTo(view.zoom*wheelFactor(event.deltaY,event.deltaMode,view.height),
      event.clientX-rect.left-port.clientLeft,event.clientY-rect.top-port.clientTop)
  }
  onMount(()=>{
    measure()
    const observer=new ResizeObserver(()=>measure())
    observer.observe(port)
    port.addEventListener('wheel',wheel,{passive:false})
    return ()=>{cancelFocus();observer.disconnect();port.removeEventListener('wheel',wheel);settle()}
  })
  function keyboard(event:KeyboardEvent){
    if(event.target!==port && event.target!==slider)return
    if(event.target===port && ink && inkEnabled && authoring && !concealed && !event.isComposing &&
        !event.defaultPrevented && (event.ctrlKey || event.metaKey) && !event.altKey){
      const key=event.key.toLowerCase()
      if(key==='z' || key==='y' && !event.shiftKey){
        event.preventDefault()
        if(event.repeat || !ink.layer || ink.busy || !ink.ready)return
        const undo=key==='z' && !event.shiftKey
        if(undo?ink.layer.canUndo:ink.layer.canRedo){
          cancelPan();void ink.change(ink.layer.revision,{action:undo?'undo':'redo'})
        }
        return
      }
    }
    const action=canvasKey(event,bindings)
    if(action==='closer' || action==='farther'){
      event.preventDefault();zoomTo(view.zoom*(action==='closer'?1.15:1/1.15));return
    }
    if(event.target===slider){
      if((level===0 && ['ArrowLeft','ArrowDown','Home'].includes(event.key)) ||
         (level===100 && ['ArrowRight','ArrowUp','End'].includes(event.key)))resist([level===0?'far':'near'])
      return
    }
    if(action){
      event.preventDefault()
      const dx=action==='ArrowLeft'?-80:action==='ArrowRight'?80:0
      const dy=action==='ArrowUp'?-80:action==='ArrowDown'?80:0
      apply(fitView(view.x+dx/view.zoom,view.y+dy/view.zoom,view.zoom,view.height))
    }else if(event.key.startsWith('Arrow') && !event.ctrlKey && !event.metaKey && !event.altKey && !event.shiftKey){
      event.preventDefault()
    }
  }
  function startDrag(event:PointerEvent){
    if(event.target!==surface || gesture || event.button!==0 || busy || error || !view.height || drag)return
    port.focus({preventScroll:true})
    surface.setPointerCapture(event.pointerId)
    drag={id:event.pointerId,px:event.clientX,py:event.clientY}
  }
  function pan(event:PointerEvent){
    if(gesture){updateFocus(event);return}
    if(!drag || drag.id!==event.pointerId)return
    const result=dragView(view,event.clientX-drag.px,event.clientY-drag.py)
    // Carry sub-unit movement across events. Release accumulated pressure on
    // a clamped axis so reversing the drag immediately pans away from its edge.
    drag.px=result.edges.some(e=>e==='left' || e==='right') ? event.clientX : drag.px+(view.x-result.pose.x)*view.zoom
    drag.py=result.verticalClamped ? event.clientY : drag.py+(view.y-result.pose.y)*view.zoom
    apply(result)
  }
</script>

<svelte:window onkeydown={keyboard} onblur={cancelPan} onpointerdowncapture={pointerEntry}
  onpointerupcapture={pointerReleased} onpointercancelcapture={pointerReleased} onclickcapture={consumeClick} onfocusin={focusTransfer}/>
<div class="canvas-shell" class:concealed class:viewing={!authoring} inert={concealed}>
  <div class="frame">
    <!-- A native scroll region needs a tab stop for the consumer's pan keys. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="viewport" bind:this={port} role="region" aria-label={name+' canvas'} tabindex="0" data-role="canvas" onscroll={readScroll}>
      <div class="track" bind:this={track}>
        <div class="surface" bind:this={surface} onpointerdown={startDrag} onpointermove={pan} onpointerup={finishFocus} onpointercancel={captureEnded} onlostpointercapture={captureEnded}>
          {#each suggestions as point (point.side)}
            {@const left=point.x*projection.scale-projection.start}
            {#if left<projection.offset+projection.width && left+480*projection.scale>projection.offset}
              <FocusPlacement {left} top={point.y*projection.scale} scale={projection.scale}
                side={point.side} create={()=>suggest(point)}/>
            {/if}
          {/each}
          {#each details as detail (detail.focus.id)}
            {@const rect = preview?.id===detail.focus.id ? preview.rect : detail.focus.rect}
            {@const left = rect.x * projection.scale - projection.start}
            {#if left < projection.offset + projection.width && left + rect.width * projection.scale > projection.offset}
              <WorkspaceFocus {authoring} activationKey={bindings.Enter} expand={()=>expand(detail.focus.id)} actionsOpen={actionsFor===detail.focus.id} openActions={control=>openActions(detail.focus.id,control)} {detail} {rect} {left} scale={projection.scale} selected={selectedFocus===detail.focus.id}
                locked={busy || (authoring && focusLocked)} choose={()=>selectFocus?.(detail.focus.id)}
                begin={(event,handle)=>beginFocus(event,detail.focus,handle)}/>
            {/if}
          {/each}
          {#if ink}
            <WorkspaceInkLayer bind:this={inkLayer} session={ink} {projection} tool={inkTool} brush={inkBrush}
              radius={inkRadius} enabled={authoring && inkEnabled && !concealed && !busy && !error} begin={beginInk}/>
          {/if}
        </div>
      </div>
    </div>
    <div class="feedback" role="status">
      {#each focusEdges as edge (edge)}<span class={'edge '+edge}>{edge==='left'?'Left limit':edge==='right'?'Right limit':edge==='top'?'Upper limit':'Lower limit'}</span>{/each}
      {#each edges as edge (edge)}<span class={'edge '+edge}>{captions[edge]}</span>{/each}
    </div>
  </div>
  {#if authoring}
  <div class="tools" id={concealed ? undefined : "project-view-controls"} hidden={!viewMenu} aria-label="View controls">
    <span>X {view.x} · Y {view.y}</span>
    <button disabled={busy || !!error} onclick={()=>apply(fitView(0,0,view.zoom,view.height))}>Return to origin</button>
    <div class="zoom">
      <button aria-label="Zoom out" disabled={busy || !!error} onclick={()=>zoomTo(view.zoom/1.15)}>−</button>
      <input type="range" aria-label="Workspace zoom" aria-valuetext={level<=0?'Widest view':level>=100?'Closest view':level<50?'Wide view':'Close view'}
        bind:this={slider} min="0" max="100" value={level} disabled={busy || !!error}
        oninput={event=>zoomTo(low+(high-low)*Number(event.currentTarget.value)/100)}
        onpointermove={event=>{
          if(!event.buttons)return
          const rect=event.currentTarget.getBoundingClientRect()
          if(event.clientX<rect.left && level===0)resist(['far'])
          if(event.clientX>rect.right && level===100)resist(['near'])
        }}/>
      <button aria-label="Zoom in" disabled={busy || !!error} onclick={()=>zoomTo(view.zoom*1.15)}>+</button>
    </div>
  </div>
  {/if}
  {#if !authoring && ink?.notice && !ink.ready}
    <div class="view-error" role="status">{ink.notice} <button disabled={ink.busy} onclick={()=>ink?.refresh()}>Reload drawings</button></div>
  {/if}
  {#if error}<div class="view-error" role="alert">{error} <button onclick={reload}>Reload saved view</button></div>{/if}
</div>

<style>
  .concealed {visibility:hidden}
  .canvas-shell {grid-column:2;grid-row:2;min-width:0}
  .canvas-shell.viewing {grid-area:1/1}
  .canvas-shell,.frame {min-height:0;flex:1;display:flex;flex-direction:column}
  .frame {position:relative}
  .viewport {flex:1;min-height:0;overflow-x:scroll;overflow-y:hidden;direction:ltr;background:var(--paper);border:1px solid var(--line)}
  .track {height:100%;overflow:clip}
  .surface {height:100%;background:var(--paper);cursor:grab;touch-action:none;user-select:none}
  .surface {position:relative}
  .surface:active {cursor:grabbing}
  .tools,.zoom {display:flex;align-items:center;gap:.4rem}
  .tools[hidden] {display:none}
  .tools,.view-error {position:absolute;z-index:4;top:var(--bar-height);left:clamp(.5rem,29vw,20rem);max-width:calc(100% - 1rem);
    flex-wrap:wrap;gap:.5rem;padding:.65rem;background:var(--paper);border:1px solid var(--line);border-radius:.4rem}
  .view-error {top:auto;bottom:.5rem}
  .tools span {font-variant-numeric:tabular-nums}
  .tools button {font:inherit;padding:.2rem .5rem}
  .zoom input {width:clamp(5rem,14vw,11rem);accent-color:var(--accent)}
  .feedback {position:absolute;inset:0 0 1rem;pointer-events:none}
  .edge {position:absolute;background:var(--paper);border:1px solid var(--accent);border-radius:.4rem;padding:.15rem .55rem;font-size:.85rem;
    animation:recoil .22s ease-out}
  .left {left:.25rem;top:45%;--dx:6px}
  .right {right:.25rem;top:45%;--dx:-6px}
  .top,.far {top:.25rem;left:32%;--dy:5px}
  .bottom,.near {bottom:.25rem;left:32%;--dy:-5px}
  .near,.far {left:54%}
  @keyframes recoil {50% {transform:translate(var(--dx,0),var(--dy,0))}}
  @media(prefers-reduced-motion:reduce){.edge {animation:none}}
</style>
