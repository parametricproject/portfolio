<script lang="ts">
  import type {DrawContent} from './focus-contract'
  let {draw=$bindable(),chooseKind=false,scope='draw-placement'}:{draw:DrawContent;chooseKind?:boolean;scope?:string}=$props()
</script>
{#if chooseKind}<label>Mark <select data-role={scope+'-kind'} bind:value={()=>draw.kind,value=>draw={...draw,kind:value}}>{#each ['freehand','line','arrow','rectangle','ellipse'] as kind}<option value={kind}>{kind}</option>{/each}</select></label>{/if}
<label>Stroke <input type="color" data-role={scope+'-stroke'} bind:value={()=>draw.stroke,value=>draw={...draw,stroke:value}}/></label>
<label>Width <input type="number" min="1" max="64" step="1" data-role={scope+'-width'} bind:value={()=>draw.width,value=>draw={...draw,width:value}}/></label>
<label><input type="checkbox" data-role={scope+'-dashed'} bind:checked={()=>draw.dashed,value=>draw={...draw,dashed:value}}/> Dashed</label>
{#if draw.kind==='ellipse' || draw.kind==='rectangle'}
  <label><input type="checkbox" checked={!!draw.fill} onchange={e=>draw={...draw,fill:e.currentTarget.checked?draw.stroke:''}}/> Fill</label>
  {#if draw.fill}<label>Fill color <input type="color" data-role={scope+'-fill'} bind:value={()=>draw.fill,value=>draw={...draw,fill:value}}/></label>{/if}
{/if}
<label>Opacity <input type="number" min="0" max="1" step=".05" data-role={scope+'-opacity'} bind:value={()=>draw.opacity,value=>draw={...draw,opacity:value}}/></label>
<style>label {display:block;margin:.2rem 0}input,select {max-width:100%}input[type=number] {width:4.5rem}</style>
