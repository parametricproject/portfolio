<script lang="ts">
  import {untrack} from 'svelte'
  import type {DrawContent} from './focus-contract'
  import {makeMark,newDraw,newImage,placementDimensions,type VisualPlacement} from './visual-geometry'
  import DrawStyle from './DrawStyle.svelte'
  import MarkSurface from './MarkSurface.svelte'
  import ImagePicker from './ImagePicker.svelte'
  import ImageCanvas from './ImageCanvas.svelte'
  let {drawStyle=$bindable(),kind,placement=$bindable(),checking=$bindable(false),disabled}:{drawStyle?:DrawContent;kind:'wb04.draw'|'wb06.image';placement?:VisualPlacement;disabled:boolean;checking?:boolean}=$props()
  let initial=untrack(()=>placement && 'draw' in placement?{...placement.draw}:newDraw())
  let style=$derived(drawStyle ?? initial)
  let surface=$state<MarkSurface>()
  export function cancelGesture(){return !!surface?.cancel()}
  function chooseImage(id:string,width:number,height:number){
    if(disabled)return
    placement={rect:{x:0,y:0,...placementDimensions(width,height)},image:newImage(id)}
  }
  function defaultMark(){
    placement=makeMark(style,[{x:16,y:16},{x:96,y:64},{x:176,y:104}])
  }
  $effect(()=>{
    const current={...style}
    untrack(()=>{
      if(kind!=='wb04.draw' || !placement || !('draw' in placement) || disabled)return
      if(placement.draw.kind!==current.kind)placement=undefined
      else placement={rect:placement.rect,draw:{...current,points:placement.draw.points}}
    })
  })
</script>
<fieldset {disabled}><legend>First {kind==='wb04.draw'?'drawing':'image'}</legend>
  {#if kind==='wb04.draw'}
    <DrawStyle bind:draw={()=>style,v=>drawStyle=v} chooseKind/>
    <div class="paper"><MarkSurface bind:this={surface} {style} {disabled} existing={placement} complete={p=>placement=p}/></div>
    <button type="button" onclick={defaultMark}>Use sample mark</button>
  {:else}
    <ImagePicker {disabled} bind:checking choose={chooseImage}/>
    {#if placement && 'image' in placement}<div class="paper"><ImageCanvas image={placement.image}/></div>{/if}
  {/if}
</fieldset>
<style>fieldset {min-width:0}.paper {position:relative;width:min(100%,30rem);height:9rem;overflow:hidden;background:var(--paper);border:1px solid var(--line)}</style>
