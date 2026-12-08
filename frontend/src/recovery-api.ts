import {isPrimary,primaryFence,primaryTransfer,requirePrimaryReselection} from './primary-client.ts'
import {RequestError} from './api.ts'

export interface RecoveryPreview {ticket:string;profileId:string;name:string;installed:boolean;bytes:number;schema:number}
function recoveryFence(){
  if(isPrimary())return primaryFence()
  const token=sessionStorage.getItem('portfolio.session')
  return ()=>{if(sessionStorage.getItem('portfolio.session')!==token)throw new RequestError(401,'session_required')}
}

async function recovery<T>(op:string,read:(response:Response)=>Promise<T>,body?:BodyInit,type?:string) {
  if(isPrimary())return primaryTransfer('/api/recovery/'+op,'POST',body,type,read)
  const check=recoveryFence()
  const token=sessionStorage.getItem('portfolio.session')
  const headers=new Headers()
  if(token)headers.set('Authorization','Bearer '+token)
  if(type)headers.set('Content-Type',type)
  const response=await fetch('/api/recovery/'+op,{method:'POST',body,headers,credentials:'omit',redirect:'error'})
  check()
  if(!response.ok){
    const {error}=await response.json()
    check()
    if(response.status===401 && token)sessionStorage.removeItem('portfolio.session')
    throw new RequestError(response.status,error)
  }
  const result=await read(response)
  check()
  return result
}
export const streamBackup=async():Promise<ReadableStream<Uint8Array>>=>{
  const check=recoveryFence()
  const body=await recovery('export',async response=>{
    if(!response.body)throw new Error('Empty backup response')
    return response.body
  })
  try{check()}catch(error){void body.cancel().catch(()=>{});throw error}
  const reader=body.getReader()
  return new ReadableStream<Uint8Array>({
    async pull(controller){
      try{
        check()
        const chunk=await reader.read()
        check()
        if(chunk.done)controller.close()
        else controller.enqueue(chunk.value)
      }catch(error){
        controller.error(error)
        await reader.cancel().catch(()=>{})
      }
    },
    cancel:reason=>reader.cancel(reason)
  },{highWaterMark:0})
}
const downloads=new Map<string,{check:()=>void;expires:number}>()
export async function requestBackupDownload():Promise<string>{
  const primary=isPrimary(),check=recoveryFence()
  const result:unknown=await recovery('download-ticket',response=>response.json())
  check()
  const ticket=result && typeof result==='object' && 'ticket' in result ? result.ticket : undefined
  if(typeof ticket!=='string' || !ticket || new URLSearchParams({ticket}).toString().length>256){
    throw new Error('Invalid backup download ticket')
  }
  if(primary){
    for(const [id,entry] of downloads)if(entry.expires<=Date.now())downloads.delete(id)
    downloads.set(ticket,{check,expires:Date.now()+60_000})
  }
  return ticket
}

export function submitBackupDownload(target:Window,origin:string,ticket:string){
  if(isPrimary()){
    const entry=downloads.get(ticket)
    downloads.delete(ticket)
    if(!entry || entry.expires<=Date.now())return false
    entry.check()
    if(origin!==window.location.origin)return false
  }
  if(target.closed || target.location.href!=='about:blank')return false
  const document=target.document
  // Retain the same-origin POST Origin even if the opener uses no-referrer.
  const referrer=document.createElement('meta')
  referrer.name='referrer'
  referrer.content='same-origin'
  document.head.append(referrer)
  const form=document.createElement('form')
  form.action=new URL('/api/recovery/download',origin).href
  form.method='POST'
  form.target='_self'
  form.enctype='application/x-www-form-urlencoded'
  const field=document.createElement('input')
  field.type='hidden'
  field.name='ticket'
  field.value=ticket
  form.append(field)
  document.body.append(form)
  try{form.submit()}
  finally{
    field.value=''
    form.remove()
  }
  return true
}

let preview:{ticket:string;check:()=>void}|undefined
async function readPreview(op:string,file?:File){
  const check=recoveryFence()
  const result=await recovery<RecoveryPreview|null>(op,r=>r.json(),file,file?'application/zip':undefined)
  check()
  if(isPrimary() && result)preview={ticket:result.ticket,check}
  return result
}
export async function inspectBackup(file:File):Promise<RecoveryPreview>{
  const result=await readPreview('inspect',file)
  if(!result)throw new Error('Empty recovery preview')
  return result
}
export const rollbackInfo=()=>readPreview('rollback-info')
async function commitRecovery(op:string,ticket:string,confirmation:string,password?:string){
  const check=recoveryFence()
  if(isPrimary()){
    if(!preview || preview.ticket!==ticket)throw new RequestError(409,'preview_required')
    preview.check()
  }
  await recovery(op,async()=>{},JSON.stringify({ticket,confirmation,password}),'application/json')
  check()
  if(isPrimary()){
    preview=undefined
    requirePrimaryReselection()
  }else sessionStorage.removeItem('portfolio.session')
}
export const restoreBackup=(ticket:string,confirmation:string,password?:string)=>commitRecovery('restore',ticket,confirmation,password)
export const rollbackBackup=(ticket:string,confirmation:string,password?:string)=>commitRecovery('rollback',ticket,confirmation,password)

export const readRecoveryStatus=async():Promise<{outcome:'restored'|'resumed'|'reverted';at:string}|null>=>recovery('status',r=>r.json())
