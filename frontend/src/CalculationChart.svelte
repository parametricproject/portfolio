<script lang="ts">
  import type {ChartContent,ChartProjection,ChartSeries,SourceBinding} from './calculation-contract'
  import type {NativeElement} from './focus-contract'
  import {chartProjection,sheetPage,RequestError} from './api'
  import {calculationReads} from './calculation-context'
  import {projectSources} from './project-sources.svelte'
  import {calculationLimit,calculationLimitMessage,newChart,chartIssue,copyChart} from './calculation-draft'
  import {previewSeries} from './chart-preview'
  import {palette} from './chart-plot'
  import ChartPlot from './ChartPlot.svelte'
  import EntityBindingLabel from './EntityBindingLabel.svelte'
  import CalculationSource from './CalculationSource.svelte'
  import type {ChartControls} from './calculation-draft'
  let {controls=$bindable(),chart=$bindable(newChart()),editable=false,dataTable=false,preview=false,disabled=false,focusId='',elementId='',revision=0,saved,elements=[],genesis=false,validity}:{controls?:ChartControls;chart?:ChartContent;editable?:boolean;dataTable?:boolean;preview?:boolean;disabled?:boolean;focusId?:string;elementId?:string;revision?:number;saved?:ChartContent;elements?:NativeElement[];genesis?:boolean;validity?:(valid:boolean)=>void}=$props()
  const reads=calculationReads(),sources=projectSources()
  let projected=$state<ChartProjection>({revision:0,series:[]}),status=$state(''),retry=$state(0),summary=$state(false)
  let field=$state<HTMLSelectElement>(),localSeries=$state(0)
  let selected=$derived(controls?.series ?? localSeries)
  function select(index:number){localSeries=index;controls=undefined}
  let series=$derived(chart.series?.[selected] as ChartSeries|undefined)
  export function focusField(){field?.focus({preventScroll:true})}
  $effect(()=>{
    const scope=reads?.scope(),f=focusId,id=elementId,rev=revision,content=copyChart(chart),local=preview || editable && (!saved || JSON.stringify(content)!==JSON.stringify(saved))
    const rows=elements,cat=sources.all?.()
    reads?.generation(f);retry
    let current=true
    status='Loading chart…';projected={revision:0,series:[]};validity?.(false)
    const request=local?previewSeries(content,rows,cat,(el,r,c,h)=>sheetPage(scope!,f,el,r,c,h,1),()=>current):scope && id?chartProjection(scope,f,id):undefined
    request?.then(result=>{
      if(!current)return
      if(!local && result.revision!==rev)throw Error('Chart changed. Refresh the Focus.')
      projected=result;status=''
      const values=result.series?.flatMap(s=>s.points ?? []) ?? []
      validity?.(!chartIssue(content,true) && !result.error && values.some(p=>p.status==='available' && Number.isFinite(p.y) && (content.type!=='scatter' || Number.isFinite(p.x))) && (content.type!=='pie' || values.every(p=>p.y===undefined || p.y>=0) && values.some(p=>p.y!>0)))
    }).catch(error=>{if(current){status=calculationLimit(error)?calculationLimitMessage:error instanceof RequestError?'Chart projection unavailable.':error.message;if(error instanceof RequestError && error.status===401)reads?.expired()}})
    return ()=>{current=false}
  })
  function addSeries(){
    if(disabled || chart.series.length>=16)return
    select(chart.series.length)
    chart.series.push({label:'Series '+(selected+1),color:palette[selected%palette.length],points:[]})
  }
  function activeSeries(){
    if(!series)addSeries()
    return chart.series[selected] as ChartSeries|undefined
  }
  function link(b:SourceBinding,category:string|undefined=undefined,label:string|undefined=undefined,x:SourceBinding|undefined=undefined){
    if(disabled)return
    const s=activeSeries()
    if(!s)return
    delete s.points
    if(b.kind==='entity'){
      delete s.source;delete s.categoryColumnId
      if(chart.type==='scatter' && !x)return
      if(x){
        if((s.xEntities?.length ?? 0)<(s.entities?.length ?? 0)){
          const index=s.xEntities?.length ?? 0
          s.entities![index]=b
          s.xEntities=[...(s.xEntities ?? []),x]
          return
        }
        s.xEntities=[...(s.xEntities ?? []),x]
      }else delete s.xEntities
      s.entities=[...(s.entities ?? []),b]
    }else{delete s.entities;delete s.xEntities;s.source=b;s.categoryColumnId=category}
    if(s.label.startsWith('Series ') && label)s.label=label
  }
  function manual(){const s=activeSeries();if(!s)return;delete s.source;delete s.entities;delete s.xEntities;delete s.categoryColumnId;s.points=[]}
  function addPoint(){const s=activeSeries();if(s && !s.source && !s.entities && (s.points?.length ?? 0)<4096)(s.points ??= []).push({label:'',y:undefined})}
  function move(by:number){
    const next=selected+by;if(next<0 || next>=chart.series.length)return
    chart.series.splice(next,0,chart.series.splice(selected,1)[0]);select(next)
  }
  function orderEntity(i:number,by:number){if(!series?.entities)return;const next=i+by;if(next<0 || next>=series.entities.length)return
    for(const bindings of [series.entities,series.xEntities])if(bindings)bindings.splice(next,0,bindings.splice(i,1)[0])}
</script>
<div class:editing={editable} class="chart-space">
  {#if editable}<fieldset {disabled}><legend>Chart</legend>
    <label>Type <select bind:this={field} data-role={'chart-type-'+elementId} bind:value={chart.type}>{#each ['bar','line','pie','scatter'] as k}<option>{k}</option>{/each}</select></label>
    <label>Title <input data-role={'chart-title-'+elementId} bind:value={chart.title}/></label>
  </fieldset>{/if}
  {#if status}<small role="status">{status}{#if editable && status!=='Loading chart…'} <button type="button" onclick={()=>retry++}>Retry preview</button>{/if}</small>
  {:else}<ChartPlot {chart} projection={projected} summary={summary || dataTable}/>{/if}
  {#if editable}
    <fieldset {disabled}><legend>Data</legend>
      <label>Series <select value={selected} onchange={e=>select(Number(e.currentTarget.value))}>{#each chart.series as s,i}<option value={i}>{s.label || 'Series '+(i+1)}</option>{/each}</select></label>
      <button type="button" disabled={chart.series.length>=16} onclick={addSeries}>Add series</button>
      {#if series}
        <label>Series label <input data-role={'series-'+elementId+'-'+selected} bind:value={series.label}/></label>
        <button type="button" disabled={selected===0} onclick={()=>move(-1)}>Earlier</button><button type="button" disabled={selected+1===chart.series.length} onclick={()=>move(1)}>Later</button>
        <button type="button" onclick={()=>{chart.series.splice(selected,1);select(Math.max(0,selected-1))}}>Remove series</button>
      {/if}
      {#if !series?.source && !series?.entities}
        <table><caption>Manual data</caption><thead><tr><th>Category</th>{#if chart.type==='scatter'}<th>X</th>{/if}<th>Value</th><th></th></tr></thead>
          <tbody>{#each series?.points ?? [] as p,i}<tr>
            <td><input aria-label={'Category '+(i+1)} data-role={'category-'+elementId+'-'+selected+'-'+i} bind:value={p.label}/></td>
            {#if chart.type==='scatter'}<td><input type="number" step="any" aria-label={'X '+(i+1)} bind:value={p.x}/></td>{/if}
            <td><input type="number" step="any" aria-label={'Value '+(i+1)} bind:value={p.y}/></td><td><button type="button" onclick={()=>series?.points?.splice(i,1)}>Remove point</button></td>
          </tr>{/each}</tbody></table><button type="button" onclick={addPoint}>Add point</button>
      {:else}
        {#if series.entities}{#each series.entities as b,i}<div>{#if chart.type==='scatter'}X {#if series.xEntities?.[i]}<EntityBindingLabel binding={series.xEntities[i]}/>{:else}Missing X{/if} · Y {/if}<EntityBindingLabel binding={b}/> <button type="button" disabled={!i} onclick={()=>orderEntity(i,-1)}>Up</button><button type="button" disabled={i+1===series.entities.length} onclick={()=>orderEntity(i,1)}>Down</button><button type="button" onclick={()=>{series?.entities?.splice(i,1);series?.xEntities?.splice(i,1)}}>Remove attribute</button></div>{/each}
        {:else if series.source?.kind==='entity'}<p><EntityBindingLabel binding={series.source}/></p>
        {:else}<p>{series.source?.kind==='sheet'?'Linked Spreadsheet range':'Linked Table view'}</p>{/if}
        <button type="button" onclick={manual}>Use manual data</button>
      {/if}
      {#if chart.type==='scatter' && series?.entities && (series.xEntities?.length ?? 0)<series.entities.length}
        <small>Choose the X and Y for point {(series.xEntities?.length ?? 0)+1}.</small>
      {/if}
      <CalculationSource bind:selection={()=>controls?.source,value=>{controls=value?{series:selected,source:value}:undefined}} {elements} chart scatter={chart.type==='scatter'} choose={link} {disabled}/>
    </fieldset>
    <details><summary>Axis, legend and color</summary><fieldset {disabled}><legend>Appearance</legend>
      <label>X axis <input bind:value={chart.xLabel}/></label><label>Y axis <input bind:value={chart.yLabel}/></label>
      <label><input type="checkbox" bind:checked={chart.legend}/> Show legend</label>
      {#if series}<label>Series color <input type="color" bind:value={series.color}/></label>{/if}
    </fieldset></details>
    <label><input type="checkbox" bind:checked={summary}/> Show chart data table</label>
    {#if chartIssue(chart,genesis)}<small role="status">{chartIssue(chart,genesis)}</small>{/if}
  {/if}
</div>
<style>.chart-space{height:100%;max-height:100%;overflow:hidden}.editing{overflow:auto}fieldset{min-width:0;padding:.3rem;margin:.25rem 0;border:1px solid var(--line)}label{display:inline-flex;gap:.25rem;align-items:center;margin:.15rem}input{min-width:0;max-width:9rem}td input{width:6rem}table{max-width:100%}</style>
