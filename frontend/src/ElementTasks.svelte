<script lang="ts">
  import type {ElementOperation,ElementRecord,ImageElement} from './focus-contract'
  import {selectedElements,taskAllowed} from './element-geometry'
  let {rows,ids,disabled,apply,reviewDelete}:{
    rows:ElementRecord[];ids:string[];disabled:boolean
    apply:(operation:ElementOperation)=>void;reviewDelete:()=>void
  }=$props()
  const operations=['move','resize','rotate','group','ungroup','lock','unlock','duplicate','layer','delete','align'] as const
  let action=$state<ElementOperation['action']>('move')
  let dx=$state(16),dy=$state(0),degrees=$state(15),step=$state<1|-1>(1)
  let width=$state(480),height=$state(320)
  let edge=$state<'left'|'center'|'right'|'top'|'middle'|'bottom'>('left')
  let targets=$derived(selectedElements(rows,ids))
  $effect(()=>{width=targets[0]?.rect.width ?? 480;height=targets[0]?.rect.height ?? 320})
  function resizeDimension(axis:'width'|'height',value:number){
    const row=targets[0]
    if(axis==='width')width=value
    else height=value
    if(row?.type!=='wb06.image' || !(row as ImageElement).image.aspect || !Number.isInteger(value) || value<=0)return
    if(axis==='width')height=Math.max(1,Math.round(value*row.rect.height/row.rect.width))
    else width=Math.max(1,Math.round(value*row.rect.width/row.rect.height))
  }
  function valid(){
    switch(action){
      case 'move':return Number.isInteger(dx) && Number.isInteger(dy) && !!(dx || dy)
      case 'resize':return Number.isInteger(width) && Number.isInteger(height) && width>0 && height>0
      case 'rotate':return Number.isInteger(degrees) && Math.abs(degrees)<=360 && !!(degrees%360)
      default:return true
    }
  }
  function run(){
    if(!valid() || !taskAllowed(action,rows,ids))return
    switch(action){
      case 'delete':reviewDelete();break
      case 'move':apply({action,ids,dx,dy});break
      case 'resize':apply({action,ids,rect:{...targets[0].rect,width,height}});break
      case 'rotate':apply({action,ids,degrees});break
      case 'align':apply({action,ids,edge});break
      case 'layer':apply({action,ids,step});break
      case 'create':break
      default:apply({action,ids})
    }
  }
</script>

<fieldset {disabled}>
  <legend>Composition</legend>
  <div>{targets.length} selected</div>
  <label>Task <select bind:value={action}>
    {#each operations as op}<option value={op} disabled={!taskAllowed(op,rows,ids)}>{op[0].toUpperCase()+op.slice(1)}</option>{/each}
  </select></label>
  {#if action==='move'}
    <label>Horizontal offset <input type="number" bind:value={dx}/></label>
    <label>Vertical offset <input type="number" bind:value={dy}/></label>
  {:else if action==='resize'}
    <label>Width <input type="number" min="1" value={width} oninput={e=>resizeDimension('width',e.currentTarget.valueAsNumber)}/></label>
    <label>Height <input type="number" min="1" value={height} oninput={e=>resizeDimension('height',e.currentTarget.valueAsNumber)}/></label>
  {:else if action==='rotate'}
    <label>Degrees clockwise <input type="number" min="-360" max="360" bind:value={degrees}/></label>
  {:else if action==='layer'}
    <label>Direction <select bind:value={step}><option value={1}>Forward</option><option value={-1}>Backward</option></select></label>
  {:else if action==='align'}
    <label>Align to <select bind:value={edge}>{#each ['left','center','right','top','middle','bottom'] as e}<option value={e}>{e}</option>{/each}</select></label>
  {/if}
  <button disabled={!taskAllowed(action,rows,ids) || !valid()} onclick={run}>{action==='delete'?'Review deletion…':'Apply '+action}</button>
</fieldset>
<style>
  fieldset {min-width:0;margin:.5rem 0;padding:.4rem;border:1px solid var(--line)}
  label {display:block;margin:.25rem 0}select,input {max-width:100%}input {width:5rem}
  button {padding:.2rem .4rem}
</style>
