// Run from frontend with Node's TypeScript stripping enabled.
import assert from 'node:assert/strict'
import {performance} from 'node:perf_hooks'
import {build} from 'vite'
import {plotChart} from '../src/chart-plot.ts'

const result=await build({logLevel:'error',ssr:{noExternal:true},build:{ssr:'test/project-render.ts',write:false,minify:false}})
const entry=result.output.find(c=>c.type==='chunk' && c.isEntry)
const {chartPlot}=await import('data:text/javascript;base64,'+Buffer.from(entry.code).toString('base64'))
function measure(run,count){
  for(let i=0;i<3;i++)run()
  const times=[]
  for(let i=0;i<count;i++){
    const start=performance.now()
    run()
    times.push(performance.now()-start)
  }
  times.sort((a,b)=>a-b)
  return [times[Math.floor(count*.5)],times[Math.ceil(count*.95)-1]].map(n=>n.toFixed(2))
}
for(const type of ['bar','line','pie','scatter']){
  const count=type==='pie'?1:16
  const defs=Array.from({length:count},(_,i)=>({label:'Series '+(i+1),color:'#3976a2'}))
  const chart={type,title:'Full chart',xLabel:'Time',yLabel:'Value',legend:true,series:defs}
  const projection={revision:7,projectionRevision:31,series:defs.map((s,i)=>({label:s.label,
    points:Array.from({length:4096/count},(_,j)=>({label:'Point '+(j+1),x:j-20,y:type==='pie'?j+1:Math.sin(j)*128+i,status:'available'}))}))}
  const plot=plotChart(chart,projection)
  assert.equal(plot.error,'')
  const html=chartPlot(chart,projection)
  assert.doesNotMatch(html,/NaN|Infinity/)
  const geometry=measure(()=>plotChart(chart,projection),60)
  const render=measure(()=>chartPlot(chart,projection),20)
  console.log([type,plot.shapes.length,...geometry,...render,Buffer.byteLength(html)].join('\t'))
}
