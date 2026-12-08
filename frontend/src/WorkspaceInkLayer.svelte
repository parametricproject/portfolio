<script lang="ts">
  import {onDestroy} from 'svelte'
  import DrawMark from './DrawMark.svelte'
  import type {DrawContent} from './focus-contract'
  import type {InkSession} from './workspace-ink-session.svelte'
  import {BoardStroke,EraserSweep,inkPoint,inkLeft,inkVisible,type InkMark,type InkProjection,type InkTool} from './workspace-ink'
  import type {Point} from './element-geometry'
  let {session,projection,tool,brush,radius,enabled,begin}:{
    session:InkSession;projection:InkProjection;tool:InkTool;brush:DrawContent;radius:number;enabled:boolean;begin:()=>boolean
  }=$props()
  let layer!:HTMLDivElement
  let gesture=$state.raw<{id:number;revision:number;epoch:number;owner:InkSession;tool:InkTool;stroke?:BoardStroke;erase?:EraserSweep}>()
  let preview=$state.raw<InkMark>(),erased=$state.raw<Set<string>>(new Set())
  let cursor=$state<Point>()
  let armed=$derived(enabled && tool!=='navigate')
  function position(e:PointerEvent){return inkPoint({x:e.clientX,y:e.clientY},layer.getBoundingClientRect(),projection)}
  export function drawing(){return !!gesture}
  export function cancel(){
    const active=gesture
    gesture=undefined;preview=undefined;cursor=undefined;erased=new Set()
    if(active && layer.hasPointerCapture(active.id))layer.releasePointerCapture(active.id)
    return !!active
  }
  function down(e:PointerEvent){
    if(!armed || gesture || !e.isPrimary || e.button!==0)return
    e.preventDefault();e.stopPropagation()
    if(!session.ready || (tool==='erase'?session.busy:!session.canDraw()) || !session.layer || !begin())return
    if(tool!=='erase' && (!Number.isFinite(brush.width) || brush.width<1 || brush.width>64 ||
       !Number.isFinite(brush.opacity) || brush.opacity<0 || brush.opacity>1)){
      session.notice='Choose a width from 1 to 64 and opacity from 0 to 1.'
      return
    }
    const point=position(e),revision=session.layer.revision
    layer.setPointerCapture(e.pointerId)
    gesture={id:e.pointerId,revision,epoch:session.epoch,owner:session,tool,...(tool==='erase'?
      {erase:new EraserSweep(session.layer.entries,point,radius)}:{stroke:new BoardStroke(e.pointerId,revision,brush,point)})}
    update(e)
  }
  function update(e:PointerEvent){
    if(!armed || !e.isPrimary)return
    const at=position(e),active=gesture
    if(tool==='erase')cursor=at
    if(active?.id!==e.pointerId)return
    for(const sample of [...(e.getCoalescedEvents?.() ?? []),e]){
      const point=sample===e?at:position(sample)
      if(active.erase)active.erase.update(point)
      else preview=active.stroke?.update(e.pointerId,point)
    }
    if(active.erase)erased=new Set(active.erase.ids)
  }
  function up(e:PointerEvent){
    const active=gesture
    if(!active || active.id!==e.pointerId)return
    update(e)
    const mark=preview,erase=active.erase?.command()
    cancel()
    if(!armed || active.owner!==session || active.epoch!==session.epoch || active.tool!==tool)return
    if(active.erase?.overflow){session.notice='Erase up to 256 marks in one sweep. Try a smaller sweep.';return}
    if(erase)void session.change(active.revision,erase)
    else if(mark)void session.draw(active.epoch,mark)
  }
  function lost(e:PointerEvent){if(gesture?.id===e.pointerId)cancel()}
  function transfer(e:Event){if(gesture && e.target!==layer)cancel()}
  $effect(()=>{
    const active=gesture
    if(active && (!armed || active.owner!==session || active.tool!==tool || active.epoch!==session.epoch || !!active.erase && (session.busy || session.layer?.revision!==active.revision)))cancel()
  })
  onDestroy(cancel)
</script>
<svelte:window onblur={cancel} onpointerdowncapture={transfer} onfocusin={transfer}/>
{#snippet mark(value:InkMark)}
  <div class="mark" style:left={inkLeft(value.rect.x,projection)+'px'} style:top={value.rect.y*projection.scale+'px'}
    style:width={value.rect.width+'px'} style:height={value.rect.height+'px'} style:transform={'scale('+projection.scale+')'}>
    <DrawMark mark={value}/>
  </div>
{/snippet}
<!-- The canvas owns keyboard navigation. Tool controls reside in the Workspace rail. -->
<div class="ink" class:armed class:waiting={armed && (!session.ready || session.full || tool==='erase' && session.busy)} role="group" aria-label="Workspace drawings" bind:this={layer}
  style:left={projection.offset+'px'} style:width={projection.width+'px'}
  onpointerdown={down} onpointermove={update} onpointerup={up} onpointercancel={lost} onlostpointercapture={lost}
  onpointerleave={()=>{if(!gesture)cursor=undefined}}>
  {#each session.layer?.entries ?? [] as entry (entry.id)}
    {#if !erased.has(entry.id) && !session.erasing.has(entry.id) && inkVisible(entry,projection)}{@render mark(entry)}{/if}
  {/each}
  {#each session.queued as pending}
    {#if inkVisible(pending,projection)}{@render mark(pending)}{/if}
  {/each}
  {#if preview}{@render mark(preview)}{/if}
  {#if armed && tool==='erase' && cursor}<div class="eraser" aria-hidden="true" style:left={inkLeft(cursor.x,projection)+'px'}
    style:top={cursor.y*projection.scale+'px'} style:width={2*radius*projection.scale+'px'} style:height={2*radius*projection.scale+'px'}></div>{/if}
</div>
<style>
  .ink {position:absolute;z-index:2;inset-block:0;overflow:clip;pointer-events:none}
  .ink.armed {pointer-events:auto;touch-action:none;cursor:crosshair}
  .ink.waiting {cursor:progress}
  .mark,.eraser {position:absolute;pointer-events:none}
  .mark {transform-origin:top left}
  .eraser {border:1px solid var(--accent);border-radius:50%;box-shadow:0 0 0 1px var(--paper);transform:translate(-50%,-50%)}
</style>
