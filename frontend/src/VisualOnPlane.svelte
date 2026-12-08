<script lang="ts">
  import {untrack} from 'svelte'
  import type {NativeElement} from './focus-contract'
  import type {VisualDraft,VisualValue} from './visual-draft'
  import {copyVisual} from './visual-draft'
  import type {Point} from './element-geometry'
  import {cropCorner,localPoint,drawPoints,imageFrame,wholeCrop,isConnector} from './visual-geometry'
  import ImageCanvas from './ImageCanvas.svelte'
  import DrawMark from './DrawMark.svelte'
  let {draft=$bindable(),row,rows,compositionRevision,cropMode,sample,disabled,point}:{
    draft:VisualDraft;row:NativeElement;rows:NativeElement[];cropMode:boolean;sample:number;compositionRevision?:number;disabled:boolean;point:(e:PointerEvent)=>Point
  }=$props()
  let metrics=$state({width:0,height:0})
  let gesture=$state<{id:number;control:HTMLElement;handle:string;initial:VisualValue;revision:number;composition?:number}>()
  let preview=$state<VisualValue>()
  let value=$derived(preview ?? draft.visual)
  let frame=$derived('image' in value && metrics.width ? imageFrame(row.rect.width,row.rect.height,metrics.width,metrics.height,{...value.image,crop:wholeCrop(),fit:'contain'}) : undefined)
  function measured(width:number,height:number){if(width!==metrics.width || height!==metrics.height)metrics={width,height}}
  export function cancel(){
    if(!gesture)return false
    const {id,control}=gesture
    gesture=undefined;preview=undefined
    if(control.hasPointerCapture(id))control.releasePointerCapture(id)
    return true
  }
  $effect(()=>{
    // Each read is part of the basis for a handle drag. A target may have moved
    // at the new composition revision even when this connector is unchanged.
    row.contentRevision;row.rect;row.rotation;compositionRevision;disabled;cropMode
    untrack(cancel)
  })
  function down(e:PointerEvent,handle:string){
    if(gesture || disabled || !e.isPrimary || e.button!==0)return
    e.preventDefault();e.stopPropagation()
    const control=e.currentTarget as HTMLElement
    control.focus({preventScroll:true});control.setPointerCapture(e.pointerId)
    gesture={id:e.pointerId,handle,control,initial:copyVisual(draft.visual),revision:draft.revision,composition:compositionRevision}
  }
  function move(e:PointerEvent){
    if(!gesture || gesture.id!==e.pointerId)return
    const next=copyVisual(gesture.initial),world=point(e),p=localPoint(row,world),handle=gesture.handle
    if('image' in next && frame){
      next.image.crop=cropCorner(next.image.crop,{x:(p.x*row.rect.width-frame.x)/frame.width,y:(p.y*row.rect.height-frame.y)/frame.height},handle)
    }else if('draw' in next){
      const i=Number(handle),d=next.draw,side=i===0?'start':'end',a=isConnector(d)&&d[side]
      const unit=(v:number)=>Math.max(0,Math.min(1,v))
      if(a){
        const target=rows.find(r=>r.id===a.targetId)
        if(!target)return
        const pos=localPoint(target,world)
        d[side]={...a,x:unit(pos.x),y:unit(pos.y)}
      }else d.points[i]=isConnector(d)?p:{x:unit(p.x),y:unit(p.y)}
    }
    preview=next
  }
  function up(e:PointerEvent){
    if(!gesture || gesture.id!==e.pointerId)return
    move(e)
    const result=preview,revision=gesture.revision,composition=gesture.composition
    cancel()
    if(result && !disabled && draft.revision===revision && composition===compositionRevision)draft.visual=result
  }
  function transfer(e:Event){if(gesture && e.target!==gesture.control)cancel()}
</script>
<svelte:window onblur={cancel} onfocusin={transfer} onpointerdowncapture={transfer}/>
{#snippet grip(handle:string,x:number,y:number,label:string)}
  <button class="point" type="button" title={label} aria-label={label} {disabled} style:left={x+'px'} style:top={y+'px'}
    onpointerdown={e=>down(e,handle)} onpointermove={move} onpointerup={up} onlostpointercapture={cancel} onpointercancel={cancel}></button>
{/snippet}
{#if 'draw' in value}
  <DrawMark mark={{...row,draw:value.draw}} {rows}/>
  {#each drawPoints({...row,draw:value.draw},rows) as p,i}
    {#if isConnector(value.draw) || i===sample}{@render grip(String(i),p.x,p.y,'Adjust point '+(i+1))}{/if}
  {/each}
{:else}
  <ImageCanvas image={value.image} full={cropMode} {measured}/>
  {#if cropMode && frame}
    {@const c=value.image.crop}
    <div class="crop" style:left={frame.x+c.x*frame.width+'px'} style:top={frame.y+c.y*frame.height+'px'}
      style:width={c.width*frame.width+'px'} style:height={c.height*frame.height+'px'}></div>
    {#each ['nw','ne','sw','se'] as corner}
      {@render grip(corner,frame.x+(c.x+(corner.includes('e')?c.width:0))*frame.width,frame.y+(c.y+(corner.includes('s')?c.height:0))*frame.height,'Crop '+corner)}
    {/each}
  {/if}
{/if}
<style>
  .point {position:absolute;z-index:4;transform:translate(-50%,-50%);width:.85rem;height:.85rem;min-width:0;padding:0;pointer-events:auto;touch-action:none;border:2px solid var(--accent);border-radius:50%;background:var(--paper)}
  .crop {position:absolute;box-sizing:border-box;border:2px dashed var(--accent);pointer-events:none}
</style>
