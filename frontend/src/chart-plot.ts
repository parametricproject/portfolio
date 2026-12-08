import type {ChartContent,ChartProjection} from './calculation-contract'
import {calculationLimitMessage} from './calculation-draft.ts'
export type ProjectedPoint=ChartProjection['series'][number]['points'][number]
export const palette=['#3976a2','#bf693f','#53825e','#8068a0','#b48a38','#428987']
export function seriesColor(chart:ChartContent,i:number){
  const color=chart.series?.[i]?.color
  return color && /^#[0-9a-f]{6}$/i.test(color)?color:palette[i%palette.length]
}
export function plotPoint(p:ProjectedPoint,kind:ChartContent['type']){
  return (!p.status || ['ok','available','number','valid'].includes(p.status)) && Number.isFinite(p.y) &&
    (kind!=='scatter' || Number.isFinite(p.x)) && (kind!=='pie' || p.y!>=0)
}
const projectionMessages:Record<string,string>={
  budget:calculationLimitMessage,missing:'A linked source is missing. Select another source.',
  empty:'Enter values or choose a source with numeric data.',negative_pie:'Pie values must be nonnegative.',
  invalid_pie_total:'Pie needs a finite positive total.'
}
export function plotChart(chart:ChartContent,projection:ChartProjection){
  const series=projection.series ?? []
  if(projection.error || series.length>16 || series.reduce((n,s)=>n+(s.points?.length ?? 0),0)>4096)
    return {error:projectionMessages[projection.error ?? ''] || projection.error || 'Narrow the chart to 16 series and 4,096 points.',shapes:[]}
  if(chart.type==='pie' && series.some(s=>s.points?.some(p=>p.y!==undefined && p.y<0)))return {error:'Pie values must be nonnegative.',shapes:[]}
  const points=series.flatMap(s=>(s.points ?? []).filter(p=>plotPoint(p,chart.type)))
  const shapes:{kind:'path'|'circle'|'rect';d?:string;x?:number;y?:number;width?:number;height?:number;color:string;label:string}[]=[]
  if(!points.length)return {error:'Enter values or choose a source with numeric data.',shapes}
  const extent=(numbers:number[])=>[Math.min(0,...numbers),Math.max(0,...numbers)]
  const [lo,hi]=extent(points.map(p=>p.y!)),[left,right]=extent(points.map(p=>p.x ?? 0))
  function fraction(n:number,a:number,b:number){
    const scale=Math.max(1,Math.abs(a),Math.abs(b))
    return (n/scale-a/scale)/((b/scale-a/scale)||1)
  }
  const y=(v:number)=>164-144*fraction(v,lo,hi)
  const count=Math.max(1,...series.map(s=>s.points?.length ?? 0))
  const step=350/count
  let angle=-Math.PI/2
  const largest=Math.max(1,...points.map(p=>p.y!)),total=points.reduce((s,p)=>s+p.y!/largest,0)
  if(chart.type==='pie' && (!total || series.length!==1))return {error:'Pie needs one series with a positive total.',shapes}
  for(const [i,s] of series.entries()){
    const color=seriesColor(chart,i)
    let line=''
    for(const [j,p] of (s.points ?? []).entries()){
      if(!plotPoint(p,chart.type)){if(line){shapes.push({kind:'path',d:line,color,label:s.label});line=''}continue}
      const x=28+step*(j+.5),cy=y(p.y!),label=s.label+' · '+p.label+' · '+p.y
      if(chart.type==='pie'){
        if(!p.y)continue
        const delta=2*Math.PI*(p.y/largest)/total,next=angle+delta
        const xy=(a:number)=>[204+72*Math.cos(a),92+72*Math.sin(a)].join(' ')
        const d='M204 92 L'+xy(angle)+' A72 72 0 0 1 '+xy(angle+delta/2)+' A72 72 0 0 1 '+xy(next)+' Z'
        shapes.push({kind:'path',d,color:j===0?color:palette[(i+j)%palette.length],label});angle=next
      }else if(chart.type==='bar'){
        const width=.8*step/series.length
        shapes.push({kind:'rect',x:x-.4*step+i*width,y:Math.min(y(0),cy),width,height:Math.abs(y(0)-cy),color,label})
      }else{
        if(chart.type==='line')line+=(line?' L':'M')+x+' '+cy
        shapes.push({kind:'circle',x:chart.type==='scatter'?28+350*fraction(p.x!,left,right):x,y:cy,color,label})
      }
    }
    if(line)shapes.push({kind:'path',d:line,color,label:s.label})
  }
  const first=series.find(s=>s.points?.length)?.points ?? []
  const indexes=[0,Math.floor((first.length-1)/2),first.length-1]
  const categoryTicks=[...new Set(indexes)].filter(i=>i>=0).map(i=>({x:28+step*(i+.5),label:first[i].label}))
  const xTicks=chart.type==='scatter'?[{x:28,label:String(left)},{x:378,label:String(right)}]:categoryTicks
  return {error:'',shapes,xTicks,yMin:lo,yMax:hi}
}
