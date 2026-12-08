<script lang="ts">
  import type {DrawContent} from './focus-contract'
  import {MarkCapture,type VisualPlacement} from './visual-geometry'
  import type {Point} from './element-geometry'
  import DrawMark from './DrawMark.svelte'
  let {style,revision=0,origin={x:0,y:0},disabled=false,complete,existing}:{
    style:DrawContent;revision?:number;origin?:Point;disabled?:boolean;complete:(value:VisualPlacement)=>void;existing?:VisualPlacement
  }=$props()
  let surface!:HTMLDivElement,capture:MarkCapture|undefined
  let liveMark=$state.raw<VisualPlacement>()
  let preview=$derived(liveMark ?? existing)
  function local(e:PointerEvent){
    const b=surface.getBoundingClientRect()
    return {x:origin.x+e.clientX-b.left,y:origin.y+e.clientY-b.top}
  }
  function down(e:PointerEvent){
    if(disabled || capture || !e.isPrimary || e.button!==0)return
    e.preventDefault();e.stopPropagation()
    surface.focus({preventScroll:true});surface.setPointerCapture(e.pointerId)
    capture=new MarkCapture(e.pointerId,revision,style,local(e))
  }
  function move(e:PointerEvent){
    if(capture?.id===e.pointerId)liveMark=capture.update(e.pointerId,local(e))
  }
  export function cancel(){
    if(!capture)return false
    const id=capture.id;capture=undefined;liveMark=undefined
    if(surface.hasPointerCapture(id))surface.releasePointerCapture(id)
    return true
  }
  function up(e:PointerEvent){
    if(capture?.id!==e.pointerId)return
    const result=capture.release(e.pointerId,revision,local(e));cancel()
    if(result && !disabled)complete(result)
  }
  function transfer(e:Event){if(e.target!==surface)cancel()}
  function lost(e:PointerEvent){if(capture?.id===e.pointerId)cancel()}
  $effect(()=>{const owner=revision;if(disabled || capture && capture.revision!==owner)cancel()})
</script>
<svelte:window onblur={cancel} onpointerdowncapture={transfer} onfocusin={transfer}/>
<!-- The rail also offers coordinate-based placement. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div class="surface" role="region" aria-label="Draw on composition" tabindex="0" bind:this={surface}
  onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={lost} onlostpointercapture={lost}
  onkeydown={e=>{if(e.key==='Escape' && cancel()){e.preventDefault();e.stopPropagation()}}}>
  {#if preview && 'draw' in preview}<div class="mark" style:left={preview.rect.x-origin.x+'px'} style:top={preview.rect.y-origin.y+'px'}
    style:width={preview.rect.width+'px'} style:height={preview.rect.height+'px'}><DrawMark mark={preview}/></div>{/if}
</div>
<style>.surface {position:absolute;inset:0;z-index:3;touch-action:none;cursor:crosshair}.mark {position:absolute;pointer-events:none}</style>
