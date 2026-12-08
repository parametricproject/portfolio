<script lang="ts">
  import type {ElementRecord} from './focus-contract'
  import {drawPoints,arrowHead,type Mark} from './visual-geometry'
  let {mark,rows=[],select,hit=false}:{mark:Mark;rows?:ElementRecord[];select?:()=>void;hit?:boolean}=$props()
  let d=$derived(mark.draw),pts=$derived(drawPoints(mark,rows))
  let path=$derived(pts.map(p=>p.x+','+p.y).join(' '))
  let head=$derived(d.kind==='arrow'?arrowHead(pts,d.width).map(p=>p.x+','+p.y).join(' '):'')
</script>
<!-- The ordered Elements rail provides keyboard activation for the same mark. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions, a11y_no_static_element_interactions -->
<svg width="100%" height="100%" class:pickable={hit || !!select} role="img" aria-label={d.kind+' drawing'} onclick={select}>
  <g opacity={d.opacity} stroke={d.stroke} stroke-width={d.width} stroke-linecap="round" stroke-linejoin="round"
    stroke-dasharray={d.dashed ? (d.width*3)+' '+(d.width*2) : undefined}>
    {#if d.kind==='ellipse'}<ellipse cx="50%" cy="50%" rx="50%" ry="50%" fill={d.fill || 'none'}/>
    {:else if d.kind==='rectangle'}<rect width="100%" height="100%" fill={d.fill || 'none'}/>
    {:else}<polyline points={path} fill="none"/>
      {#if head}<polygon points={head} stroke="none" fill={d.stroke}/>{/if}
      {#if select || hit}<polyline points={path} fill="none" stroke="transparent" stroke-dasharray="none" stroke-width={Math.max(8,d.width)}/>{/if}
    {/if}
    {#if (select || hit) && (d.kind==='rectangle' || d.kind==='ellipse')}
      <g fill="none" stroke="transparent" stroke-dasharray="none" stroke-width={Math.max(8,d.width)}>
        {#if d.kind==='rectangle'}<rect width="100%" height="100%"/>
        {:else}<ellipse cx="50%" cy="50%" rx="50%" ry="50%"/>{/if}
      </g>
    {/if}
  </g>
</svg>
<style>
  svg {display:block;overflow:visible;pointer-events:none}
  .pickable g {pointer-events:visiblePainted;cursor:pointer}
</style>
