<script lang="ts">
  import type {NativeElement} from './focus-contract'
  import type {VisualDraft} from './visual-draft'
  import {drawPoints,isConnector,wholeCrop,strokePointLimit} from './visual-geometry'
  import {elementCaption} from './work-draft'
  import {projectSources} from './project-sources.svelte'
  import ImagePicker from './ImagePicker.svelte'
  import DrawStyle from './DrawStyle.svelte'
  let {draft=$bindable(),cropMode=$bindable(),sample=$bindable(),checking=$bindable(false),row,rows,disabled}:{
    draft:VisualDraft;row:NativeElement;rows:NativeElement[];disabled:boolean;cropMode:boolean;sample:number;checking?:boolean
  }=$props()
  const sources=projectSources()
  function addPoint(){
    if(!('draw' in draft.visual))return
    const points=draft.visual.draw.points,p=points[sample]
    if(!p)return
    const adj=points[sample+1] ?? p
    points.splice(sample+1,0,{x:(p.x+adj.x)/2,y:(p.y+adj.y)/2})
    sample++
  }
  function removePoint(){
    if(!('draw' in draft.visual) || draft.visual.draw.points.length<=2)return
    draft.visual.draw.points.splice(sample,1)
    sample=Math.max(0,sample-1)
  }
  function anchor(side:'start'|'end',targetId:string){
    if(!('draw' in draft.visual))return
    const d=draft.visual.draw
    if(!targetId){
      const i=side==='start'?0:d.points.length-1,p=drawPoints({...row,draw:d},rows)[i]
      d.points[i]={x:p.x/row.rect.width,y:p.y/row.rect.height}
      delete d[side]
    }else d[side]={targetId,x:.5,y:.5}
  }
  function replace(sourceId:string){
    if(!('image' in draft.visual))return
    if(sourceId!==draft.visual.image.sourceId)draft.visual.image={...draft.visual.image,sourceId,crop:wholeCrop()}
    cropMode=false
  }
  let prefix=$derived('visual-'+draft.elementId+'-')
  let imageSource=$derived('image' in draft.visual?draft.visual.image.sourceId:undefined)
  let control:HTMLFieldSetElement|undefined
  export function focusField(){control?.querySelector<HTMLElement>('select,input,button')?.focus({preventScroll:true})}
</script>
<fieldset class="options" bind:this={control} {disabled}><legend>{draft.type==='wb04.draw'?'Draw':'Image'} options</legend>
  {#if 'draw' in draft.visual}
    <DrawStyle scope={prefix} bind:draw={draft.visual.draw}/>
    {#if isConnector(draft.visual.draw)}
      {#each ['start','end'] as which}
        {@const side=which as 'start'|'end'}
        {@const current=draft.visual.draw[side]}
        <label>{side==='start'?'Start':'End'} anchor <select data-role={prefix+side+'-target'} value={current?.targetId ?? ''} onchange={e=>anchor(side,e.currentTarget.value)}>
          <option value="">Free endpoint</option>{#each rows as target,i (target.id)}
            {#if target.id!==row.id && !('draw' in target && isConnector(target.draw))}
              <option value={target.id}>{elementCaption(target,i)}</option>
            {/if}
          {/each}
        </select></label>
        {#if current}<label>Anchor X <input type="number" min="0" max="1" step=".01" bind:value={current.x}/></label>
          <label>Anchor Y <input type="number" min="0" max="1" step=".01" bind:value={current.y}/></label>
        {:else}
          {@const p=draft.visual.draw.points[side==='start'?0:1]}
          {#if p}<label>Endpoint X <input type="number" step=".01" bind:value={p.x}/></label>
            <label>Endpoint Y <input type="number" step=".01" bind:value={p.y}/></label>{/if}
        {/if}
      {/each}
    {:else if draft.visual.draw.kind==='freehand'}
      <label>Stroke point <input type="number" min="1" max={draft.visual.draw.points.length} value={sample+1}
        oninput={e=>sample=Math.max(0,Math.min(draft.visual.draw.points.length-1,Math.floor(e.currentTarget.valueAsNumber || 1)-1))}/></label>
      <button disabled={draft.visual.draw.points.length>=strokePointLimit} onclick={addPoint}>Insert stroke point</button><button disabled={draft.visual.draw.points.length<=2} onclick={removePoint}>Remove stroke point</button>
      {@const p=draft.visual.draw.points[sample]}
      {#if p}<label>Point X <input type="number" min="0" max="1" step=".01" bind:value={p.x}/></label>
        <label>Point Y <input type="number" min="0" max="1" step=".01" bind:value={p.y}/></label>{/if}
    {/if}
  {:else}
    <label>Frame fit <select data-role={prefix+'fit'} bind:value={draft.visual.image.fit}><option value="contain">Fit</option><option value="cover">Fill</option></select></label>
    <label>Opacity <input type="number" min="0" max="1" step=".05" data-role={prefix+'opacity'} bind:value={draft.visual.image.opacity}/></label>
    <label><input type="checkbox" bind:checked={draft.visual.image.aspect}/> Preserve aspect when resizing</label>
    <button data-role={prefix+'crop-mode'} aria-pressed={cropMode} onclick={()=>cropMode=!cropMode}>{cropMode?'Preview cropped image':'Crop image'}</button>
    {#if cropMode}
      {#each ['x','y','width','height'] as field}
        <label>Crop {field} <input type="number" min="0" max="1" step=".01" data-role={prefix+'crop-'+field} bind:value={draft.visual.image.crop[field as keyof typeof draft.visual.image.crop]}/></label>
      {/each}
      <button onclick={()=>draft.visual.image.crop=wholeCrop()}>Reset crop</button>
    {/if}
    {@const source=sources.all?.()?.find(s=>s.id===imageSource)}
    <p>Source · {source ? sources.option(source) : 'Unavailable managed file'}</p>
    <ImagePicker scope={prefix} bind:checking label="Replace image" {disabled} choose={replace}/>
  {/if}
</fieldset>
<style>fieldset {min-width:0}label {display:block;margin:.3rem 0}input,select {max-width:100%}input[type=number] {width:5rem}</style>
