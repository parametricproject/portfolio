// Node-only timings of native frontend helpers with a synthetic in-memory page.
import assert from 'node:assert/strict'
import {pasteRows,pasteExternal,readWindow} from '../src/sheet-grid.ts'
import {captureDraft,restoreDraft} from '../src/project-drafts.ts'

const ids=prefix=>Array.from({length:64},(_,i)=>({id:prefix+i,size:24}))
const sheet={rows:ids('r'),columns:ids('c')}
const values=sheet.rows.map((_,r)=>sheet.columns.map((_,c)=>String(r*64+c)))
const tsv=values.map(row=>row.join('\t')).join('\n')
const empty={axes:[],cells:[]}
const cells=pasteExternal(empty,values,sheet.rows,sheet.columns,new Map()).cells
const page=JSON.stringify({revision:1,projectionRevision:1,cells:cells.map(cell=>({...cell,value:{kind:'number',number:Number(cell.input)}}))})
const base={type:'wb05.spreadsheet',sheet,patch:empty,revision:1,missing:false,focusId:'focus',elementId:'sheet'}
const owner={profileId:'profile',contextId:'context',generation:'generation'}
const scope={workspaceId:'workspace',projectId:'project'}
assert.equal(cells.length,4096)

async function measure(operation,run){
  const times=[]
  for(let i=0;i<45;i++){
    const start=performance.now()
    const count=await run()
    const ms=performance.now()-start
    assert.equal(count,4096)
    if(i>=5)times.push(ms)
  }
  times.sort((a,b)=>a-b)
  console.log(JSON.stringify({operation,trials:times.length,medianMs:+((times[19]+times[20])/2).toFixed(2),p95Ms:+times[37].toFixed(2)}))
}
await measure('decode and index a synthetic page',async()=>(await readWindow(sheet,sheet,1,async()=>JSON.parse(page))).size)
await measure('parse TSV and prepare a cell patch',()=>pasteExternal(empty,pasteRows(tsv),sheet.rows,sheet.columns,new Map()).cells.length)
await measure('encode and recover a draft in memory',()=>{
  const encoded=JSON.stringify(captureDraft(owner,scope,{...base,patch:{cells,axes:[]}}))
  return restoreDraft(JSON.parse(encoded),owner,scope,base).patch.cells.length
})
