<script lang="ts">
  import ElementContent from "./ElementContent.svelte"
  import type {FocusDetail,LogicalRect} from './focus-contract'
  import {focusLabel,resizeHandles,type FocusHandle} from './focus-geometry'

  let {detail,activationKey='Enter',authoring=true,openActions,actionsOpen=false,rect,left,scale,selected,locked,choose,expand,begin}:{
    activationKey?:string;authoring?:boolean;detail:FocusDetail;actionsOpen?:boolean;openActions:(control:HTMLButtonElement)=>void;rect:LogicalRect;left:number;scale:number;selected:boolean;locked:boolean
    expand:()=>void;choose:()=>void;begin:(event:PointerEvent,handle:FocusHandle)=>void
  }=$props()
  let awake=$state(true)
  let activity=$state(0)
  $effect(()=>{
    activity
    awake=true
    if(!selected){
      const timer=setTimeout(()=>{awake=false},5000)
      return ()=>clearTimeout(timer)
    }
  })
  function expandKey(event:KeyboardEvent){
    if(authoring || event.defaultPrevented || event.isComposing || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey)return
    if(event.key!=='Enter' && event.key!==activationKey)return
    event.preventDefault()
    if(!event.repeat)expand()
  }
  let label=$derived(focusLabel(detail.focus))
</script>

<div class="card" data-card={detail.focus.id} class:reading={!authoring} class:selected class:awake onpointermove={()=>activity++} onfocusin={()=>activity++} onkeydowncapture={()=>activity++} style:left={left+'px'} style:top={rect.y*scale+'px'}
  style:width={rect.width*scale+'px'} style:height={rect.height*scale+'px'}>
  <button class="content" type="button" data-focus={detail.focus.id} aria-label={label} aria-keyshortcuts={authoring ? undefined : 'Enter'} aria-pressed={selected}
    title={authoring ? undefined : 'Double-click or press Enter to expand'}
    disabled={locked} onclick={choose} onkeydown={expandKey}
    ondblclick={()=>{if(!authoring)expand()}}>
    <span class="composition" style:transform={'scale('+scale+')'}>
      {#each detail.elements as element (element.id)}
        <span class="element" class:visual={element.type==='wb04.draw' || element.type==='wb06.image'} style:left={element.rect.x+'px'} style:top={element.rect.y+'px'}
          style:width={element.rect.width+'px'} style:height={element.rect.height+'px'} style:transform={element.rotation ? 'rotate('+element.rotation+'deg)' : undefined}><ElementContent {element} rows={detail.elements}/></span>
      {/each}
    </span>
  </button>
  <div class="title">
    {#if detail.focus.name}<span class="name">{detail.focus.name}</span>{/if}
    {#if authoring}<button class="more" data-handle="move" type="button" title="Click for actions or drag to move" aria-haspopup="dialog" aria-expanded={actionsOpen} aria-label={'Actions for '+label} data-focus-actions={detail.focus.id}
      disabled={locked} onpointerdown={event=>begin(event,'move')}
      onclick={event=>openActions(event.currentTarget)}>…</button>{/if}
  </div>
  {#if authoring && selected}
    {#each resizeHandles as handle}
      <button class={'handle '+handle} data-handle={handle} type="button" tabindex="-1" aria-label={'Resize '+label+' ('+handle+')'}
        disabled={locked} onpointerdown={event=>begin(event,handle)}></button>
    {/each}
  {/if}
</div>

<style>
  .card {box-sizing:border-box;position:absolute;overflow:hidden;background:var(--paper);border:1px solid var(--line);border-radius:.35rem}
  .card.selected {border-color:var(--accent);box-shadow:inset 0 0 0 1px var(--accent)}
  .card.reading,.reading .element {border:0;border-radius:0;box-shadow:none}
  .reading .content:focus-visible {outline:none}
  .reading .content:focus-visible::after {content:'';position:absolute;z-index:1;left:4px;bottom:4px;width:.8rem;height:.8rem;
    border-left:3px solid var(--accent);border-bottom:3px solid var(--accent);filter:drop-shadow(0 0 1px var(--paper));pointer-events:none}
  @media (forced-colors:active) {.reading .content:focus-visible::after {border-color:Highlight;filter:none}}
  .content {position:absolute;inset:0;width:100%;height:100%;overflow:hidden;background:transparent;border:0;padding:0;text-align:left}
  .composition,.element {position:absolute;left:0;top:0;transform-origin:top left}
  .element {transform-origin:center;box-sizing:border-box;padding:.5rem;background:var(--paper);border:1px solid var(--line);white-space:pre-wrap;overflow:hidden;overflow-wrap:anywhere}
  .title {position:absolute;top:8px;left:10px;right:11px;pointer-events:none;display:flex;align-items:center;gap:.3rem}
  .title span {overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:var(--paper);font-weight:600}
  .name,.more {opacity:0}
  .awake .name,.awake .more,.selected .name,.selected .more,.card:focus-within .name,.card:focus-within .more {opacity:1}
  .more {pointer-events:auto;margin-left:auto;cursor:grab;touch-action:none;min-width:1.6rem;padding:0 .4rem;line-height:1.2;font-weight:bold}
  .more:active {cursor:grabbing}
  .handle {position:absolute;padding:0;border:0;border-radius:0;background:transparent;touch-action:none}
  .n,.s {left:10px;right:10px;height:7px;cursor:ns-resize}
  .w,.e {top:10px;bottom:10px;width:7px;cursor:ew-resize}
  .nw,.ne,.sw,.se {width:10px;height:10px;background:var(--accent)}
  .nw,.se {cursor:nwse-resize}.ne,.sw {cursor:nesw-resize}
  .n,.nw,.ne {top:0}.s,.sw,.se {bottom:0}.w,.nw,.sw {left:0}.e,.ne,.se {right:0}
  .element.visual {padding:0;border:0;background:transparent;overflow:visible}
</style>
