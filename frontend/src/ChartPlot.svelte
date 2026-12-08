<script lang="ts">
  import type {ChartContent,ChartProjection} from './calculation-contract'
  import {calculationLimitMessage} from './calculation-draft'
  import {plotChart,plotPoint,seriesColor,palette} from './chart-plot'
  let {chart,projection,summary=false}:{chart:ChartContent;projection:ChartProjection;summary?:boolean}=$props()
  const pageSize=64
  let page=$state(0)
  let total=$derived((projection.series ?? []).reduce((count,s)=>count+(s.points?.length ?? 0),0))
  let pages=$derived(Math.max(1,Math.ceil(total/pageSize)))
  let start=$derived(Math.min(page,pages-1)*pageSize)
  let plot=$derived(plotChart(chart,projection))
  let limitedPoints=$derived(projection.series?.some(s=>s.points?.some(p=>p.status==='budget')))
  let omitted=$derived((projection.series ?? []).reduce((count,s)=>count+(s.points ?? []).filter(p=>!plotPoint(p,chart.type)).length,0))
  let bounded=$derived((projection.series?.length ?? 0)<=16 && total<=4096)
  let rows=$derived(summary && bounded?(projection.series ?? []).flatMap(s=>(s.points ?? []).map(point=>({label:s.label,point}))).slice(start,start+pageSize):[])
</script>
<div class="chart">
  {#if chart.title}<strong>{chart.title}</strong>{/if}
  {#if plot.error}<span role="status">{plot.error}</span>{:else}
    <svg viewBox="0 0 400 204" role="img" aria-label={(chart.title || chart.type+' chart')+' · '+total+' points, '+omitted+' omitted'}>
      {#if chart.type!=='pie'}<path d="M24 16 V166 H382" fill="none" stroke="currentColor"/><text x="205" y="202" text-anchor="middle">{chart.xLabel}</text><text transform="translate(12,92) rotate(-90)" text-anchor="middle">{chart.yLabel}</text>
        {#each plot.xTicks ?? [] as tick}<text x={tick.x} y="182" text-anchor="middle"><title>{tick.label}</title>{tick.label.slice(0,14)}</text>{/each}
        <text x="26" y="13">{plot.yMax?.toLocaleString()}</text><text x="26" y="162">{plot.yMin?.toLocaleString()}</text>
      {/if}
      {#each plot.shapes as shape}
        {#if shape.kind==='rect'}<rect x={shape.x} y={shape.y} width={shape.width} height={shape.height} fill={shape.color}><title>{shape.label}</title></rect>
        {:else if shape.kind==='circle'}<circle cx={shape.x} cy={shape.y} r="3" fill={shape.color}><title>{shape.label}</title></circle>
        {:else}<path d={shape.d} fill={chart.type==='pie'?shape.color:'none'} stroke={shape.color}><title>{shape.label}</title></path>{/if}
      {/each}
    </svg>
  {/if}
  {#if limitedPoints && projection.error!=='budget'}<small role="status">{calculationLimitMessage}</small>{/if}
  {#if bounded && omitted}<small>{omitted} {omitted===1?'value omitted':'values omitted'}</small>{/if}
  {#if bounded}
    {#if chart.legend}<div class="legend">{#each projection.series ?? [] as s,i}<span><i style:background={seriesColor(chart,i)}></i>{s.label || 'Series '+(i+1)}</span>{#if chart.type==='pie'}{#each (s.points ?? []).slice(0,12) as p,j}<span><i style:background={j===0?seriesColor(chart,i):palette[(i+j)%palette.length]}></i>{p.label}</span>{/each}{#if (s.points?.length ?? 0)>12}<span>+{s.points!.length-12} more</span>{/if}{/if}{/each}</div>{/if}
    {#if summary}<div class="values" data-chart-data>
      {#if pages>1}<button type="button" disabled={!start} onclick={()=>page=Math.max(0,Math.min(page,pages-1)-1)}>Previous values</button>
        <span>{start+1}–{Math.min(total,start+pageSize)} of {total}</span>
        <button type="button" disabled={start+pageSize>=total} onclick={()=>page=Math.min(page+1,pages-1)}>Next values</button>{/if}
      <table><caption>Chart values</caption><thead><tr><th>Series</th><th>Category</th>{#if chart.type==='scatter'}<th>X</th>{/if}<th>Value</th></tr></thead>
      <tbody>{#each rows as row}{@const p=row.point}<tr><td>{row.label}</td><td>{p.label}</td>{#if chart.type==='scatter'}<td>{p.x ?? '—'}</td>{/if}<td>{plotPoint(p,chart.type)?p.y:p.status || 'Unavailable'}</td></tr>{/each}</tbody></table></div>{/if}
  {/if}
</div>
<style>.chart{display:grid;align-content:start;gap:.25rem;max-width:100%;max-height:100%;overflow:hidden;font-size:.9rem}.chart svg{display:block;width:100%;max-height:13rem}.chart text{fill:currentColor;font:12px system-ui}.legend{display:flex;flex-wrap:wrap;gap:.4rem}.legend i{display:inline-block;width:.65rem;height:.65rem;margin-right:.2rem}.values{overflow:auto;max-height:12rem}</style>
