<script lang="ts">
  import ElementContent from "./ElementContent.svelte"
  import {onMount,untrack} from 'svelte'
  import type {FocusDetail} from './focus-contract'
  import {visualBounds} from './visual-geometry'
  import {compositionBounds,constrainCamera,fitComposition,zoomComposition} from './expanded-camera'
  import {pageRows,pageColumns,columnName} from './sheet-grid'
  import {canvasKey,wheelFactor} from './viewport'
  import {elementCaption} from './work-draft'
  import {focusLabel} from './focus-geometry'

  let {selectedElementId=$bindable(''),selectedItemId=$bindable(''),detail,status,covered,overlay,busy,bindings,collapse,edit,retry}:{
    selectedElementId?:string;selectedItemId?:string;detail:FocusDetail;status:'loading'|'ready'|'unavailable'|'gone';covered:boolean;overlay:boolean;busy:boolean
    bindings:Record<string,string>;collapse:()=>void;edit:()=>void;retry:()=>void
  }=$props()
  let port:HTMLDivElement,collapseButton:HTMLButtonElement
  let size=$state({width:0,height:0})
  let bounds=$derived(compositionBounds(detail.elements))
  let camera=$state({x:0,y:0,scale:1})
  let selected=$derived(detail.elements.find(e=>e.id===selectedElementId))
  let chartData=$state(false)
  let sheetRow=$state(0),sheetColumn=$state(0)
  $effect(()=>{selectedElementId;sheetRow=0;sheetColumn=0;chartData=false})
  let outline=$derived(selected?.type==='wb04.draw'?visualBounds(selected,detail.elements):selected?.rect)
  let itemMissing=$derived(!!selectedItemId && (selected?.type!=='wb09.list' || !selected.work.items?.some(i=>i.id===selectedItemId)))
  let canEdit=$derived(!busy && status==='ready' && (!detail.elements.length && !selectedElementId || !!selected && !itemMissing))
  function revealItem(){
    if(itemMissing || !selectedItemId || !port)return
    const node=port.querySelector<HTMLElement>('[data-work-item="'+CSS.escape(selectedItemId)+'"]')
    const parent=node?.closest<HTMLElement>('[data-element]')
    if(parent && node)parent.scrollTop+=node.offsetTop-parent.scrollTop-parent.clientHeight/2+node.offsetHeight/2
  }
  $effect(()=>{selectedItemId;detail;covered;if(!covered)untrack(revealItem)})
  let fitting=true
  let drag:{id:number;x:number;y:number;startX:number;startY:number;moved:boolean;elementId?:string}|undefined
  $effect(()=>{
    const area=size,rect=bounds
    if(area.width && area.height)untrack(()=>{camera=fitting ? fitComposition(rect,area) : constrainCamera(camera,rect,area)})
  })
  function fit(){fitting=true;camera=fitComposition(bounds,size)}
  function zoom(factor:number,px=size.width/2,py=size.height/2){
    fitting=false
    camera=zoomComposition(camera,bounds,size,factor,px,py)
  }
  function pan(dx:number,dy:number){
    fitting=false
    camera=constrainCamera({...camera,x:camera.x+dx/camera.scale,y:camera.y+dy/camera.scale},bounds,size)
  }
  export function stopPan(){
    if(!drag)return false
    const {id}=drag
    drag=undefined
    if(port.hasPointerCapture(id))port.releasePointerCapture(id)
    return true
  }
  function down(e:PointerEvent){
    if(drag || covered || overlay || !e.isPrimary || e.button!==0)return
    const target=e.target
    if(target instanceof Element && target.closest('[data-chart-data]'))return
    if(target instanceof HTMLElement && target.scrollHeight>target.clientHeight && e.offsetX>=target.clientWidth)return
    port.focus({preventScroll:true})
    port.setPointerCapture(e.pointerId)
    const element=target instanceof Element ? target.closest<HTMLElement>('[data-element]') : null
    drag={id:e.pointerId,x:e.clientX,y:e.clientY,startX:e.clientX,startY:e.clientY,moved:false,elementId:element?.dataset.element}
  }
  function move(e:PointerEvent){
    if(drag?.id!==e.pointerId)return
    drag.moved ||= Math.hypot(e.clientX-drag.startX,e.clientY-drag.startY)>=4
    if(!drag.moved)return
    pan(drag.x-e.clientX,drag.y-e.clientY)
    drag.x=e.clientX;drag.y=e.clientY
  }
  function end(e:PointerEvent){
    if(drag?.id!==e.pointerId)return
    if(e.type==='pointerup' && !drag.moved && Math.hypot(e.clientX-drag.startX,e.clientY-drag.startY)<4 &&
      drag.elementId && detail.elements.some(row=>row.id===drag?.elementId)){
      selectedElementId=drag.elementId;selectedItemId=''
    }
    stopPan()
  }
  function transfer(e:Event){if(drag && e.target!==port)stopPan()}
  function wheel(e:WheelEvent){
    if(covered || overlay || e.ctrlKey || e.metaKey || e.altKey || !e.deltaY)return
    const target=e.target
    if(target instanceof Element && target.closest('[data-chart-data]'))return
    const element=target instanceof HTMLElement ? target.closest('.element') : null
    if(element && element.scrollHeight>element.clientHeight)return
    e.preventDefault()
    const rect=port.getBoundingClientRect()
    zoom(wheelFactor(e.deltaY,e.deltaMode,size.height),e.clientX-rect.left,e.clientY-rect.top)
  }
  function keyboard(e:KeyboardEvent){
    if(covered || overlay || e.target!==port)return
    const key=canvasKey(e,bindings)
    if(!key)return
    e.preventDefault()
    if(key==='closer' || key==='farther')zoom(key==='closer'?1.25:1/1.25)
    else pan(key==='ArrowLeft'?-80:key==='ArrowRight'?80:0,key==='ArrowUp'?-80:key==='ArrowDown'?80:0)
  }
  onMount(()=>{
    const measure=()=>{if(port.clientWidth && port.clientHeight)size={width:port.clientWidth,height:port.clientHeight}}
    measure()
    const observer=new ResizeObserver(measure)
    observer.observe(port)
    port.addEventListener('wheel',wheel,{passive:false})
    if(!overlay && !covered)collapseButton.focus({preventScroll:true})
    return ()=>{stopPan();observer.disconnect();port.removeEventListener('wheel',wheel)}
  })
</script>

<svelte:window onblur={stopPan} onfocusin={transfer} onpointerdowncapture={transfer}/>
<section class="expanded" class:covered inert={covered} aria-busy={status==='loading'} aria-label={'Expanded '+focusLabel(detail.focus)}>
  <header>
    <button bind:this={collapseButton} data-role="expanded-collapse" onclick={collapse}>Collapse</button>
    {#if detail.focus.name}<strong>{detail.focus.name}</strong>{/if}
    <div class="controls">
      <button data-role="expanded-out" aria-label="Zoom out of Focus" onclick={()=>zoom(1/1.25)}>−</button>
      <button data-role="expanded-fit" onclick={fit}>Fit composition</button>
      <button data-role="expanded-in" aria-label="Zoom into Focus" onclick={()=>zoom(1.25)}>+</button>
      {#if detail.elements.length || selectedElementId}<label>Element <select data-role="expanded-element" bind:value={selectedElementId} onchange={()=>selectedItemId=''}>
        {#if !detail.elements.some(e=>e.id===selectedElementId)}<option value={selectedElementId} disabled>Unavailable Element</option>{/if}
        {#each detail.elements as element,index (element.id)}<option value={element.id}>{elementCaption(element,index)}</option>{/each}
      </select></label>{:else}<span>No Elements</span>{/if}
      {#if selected?.type==='wb02.chart'}<label><input type="checkbox" bind:checked={chartData}/> Chart data</label>{/if}
      {#if selected?.type==='wb05.spreadsheet' && (selected.sheet.rows.length>pageRows || selected.sheet.columns.length>pageColumns)}
        <label>Sheet page <select data-role="expanded-sheet-row" bind:value={sheetRow}>{#each Array(Math.ceil(selected.sheet.rows.length/pageRows)) as _,i}<option value={i*pageRows}>Row {i*pageRows+1}</option>{/each}</select></label>
        <label>Columns <select data-role="expanded-sheet-column" bind:value={sheetColumn}>{#each Array(Math.ceil(selected.sheet.columns.length/pageColumns)) as _,i}<option value={i*pageColumns}>{columnName(i*pageColumns)}</option>{/each}</select></label>
      {/if}
      {#if selected?.type==='wb09.list' && (selected.work.items?.length || selectedItemId)}
        <label>Item <select bind:value={selectedItemId}><option value="">Whole list</option>
          {#if itemMissing}<option value={selectedItemId} disabled>Unavailable item</option>{/if}
          {#each selected.work.items ?? [] as item (item.id)}<option value={item.id}>{item.title}</option>{/each}
        </select></label>
      {/if}
      <button data-role="expanded-edit" aria-disabled={!canEdit} onclick={()=>{if(canEdit)edit()}}>Edit Focus</button>
    </div>
  </header>
  {#if status==='unavailable'}<div role="status">Could not refresh this Focus. Showing its last loaded composition. <button data-role="expanded-retry" onclick={retry}>Retry</button></div>{/if}
  <!-- This bounded region owns keyboard navigation and pointer panning. -->
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
  <div class="port" role="region" tabindex="0" aria-label="Expanded composition" data-role="expanded-port" bind:this={port}
    onkeydown={keyboard} onpointerdown={down} onpointermove={move} onpointerup={end} onpointercancel={end} onlostpointercapture={end}>
    {#each detail.elements as element (element.id)}
      <div class="element" class:drawn={element.type==='wb04.draw'} class:visual={element.type==='wb04.draw' || element.type==='wb06.image'} data-element={element.id}
        style:left={(element.rect.x-camera.x)*camera.scale+'px'} style:top={(element.rect.y-camera.y)*camera.scale+'px'}
        style:width={element.rect.width+'px'} style:height={element.rect.height+'px'} style:transform={'scale('+camera.scale+') translate('+element.rect.width/2+'px,'+element.rect.height/2+'px) rotate('+(element.rotation ?? 0)+'deg) translate('+(-element.rect.width/2)+'px,'+(-element.rect.height/2)+'px)'}><ElementContent {element} hit chartData={element.id===selectedElementId && chartData} sheetRow={element.id===selectedElementId?sheetRow:0} sheetColumn={element.id===selectedElementId?sheetColumn:0} rows={detail.elements} itemId={selectedElementId===element.id ? selectedItemId : ''}/></div>
    {/each}
    {#if selected && outline}
      <div class="selection-outline" aria-hidden="true" style:left={(outline.x-camera.x)*camera.scale+'px'}
        style:top={(outline.y-camera.y)*camera.scale+'px'} style:width={outline.width*camera.scale+'px'}
        style:height={outline.height*camera.scale+'px'} style:transform={'rotate('+(selected.type==='wb04.draw' ? 0 : selected.rotation ?? 0)+'deg)'}></div>
    {/if}
  </div>
</section>

<style>
  .expanded {position:absolute;inset:0;z-index:6;display:flex;flex-direction:column;background:var(--paper)}
  .selection-outline {position:absolute;box-sizing:border-box;border:2px solid var(--accent);pointer-events:none}
  .controls select {max-width:12rem}
  .covered {visibility:hidden;pointer-events:none}
  header,.controls {display:flex;align-items:center;gap:.4rem;flex-wrap:wrap}
  header {padding:.35rem .65rem;border-bottom:1px solid var(--line)}
  header strong {overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:25%}
  .controls {margin-left:auto}
  .port {position:relative;flex:1;min-height:0;overflow:clip;touch-action:none;cursor:grab}
  .port:active {cursor:grabbing}
  .element {position:absolute;box-sizing:border-box;transform-origin:top left;overflow:auto;white-space:pre-wrap;
    overflow-wrap:anywhere;background:var(--paper);border:1px solid var(--line);padding:.5rem}
  .drawn {pointer-events:none}
  .element.visual {padding:0;border:0;background:transparent;overflow:visible}
</style>
