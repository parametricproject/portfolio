// SPDX-License-Identifier: Apache-2.0
import type {ClientContext,Profile} from './api'
import {RequestError} from './request-error.ts'
import {heldBrowserLocks,runBrowserLock} from './browser-lock.ts'
import {browserUUID} from './browser-uuid.ts'

const scopeKey='portfolio.primary.context'
const authKey='portfolio.primary.auth'
const retryKey='portfolio.primary.retries'
const bindingKey='portfolio.primary.context-session'
const jarKey='portfolio.primary.browser-session-id'
export interface OwnerStatus {initialized:boolean;protected:boolean}
let detectedStatus:OwnerStatus|null|undefined
export const isPrimary=()=>detectedStatus!==undefined
  ? detectedStatus!==null
  : typeof window!=='undefined' && window.location?.protocol==='https:'
export async function readOwnerStatus():Promise<OwnerStatus|null>{
  const response=await fetch('/api/owner/status',{cache:'no-store',redirect:'error',credentials:'same-origin'})
  if(response.status===404){detectedStatus=null;return null}
  if(response.status===401 && window.location.protocol==='http:'){
    const value=await response.json()
    if(value?.error==='session_required'){detectedStatus=null;return null}
  }
  if(!response.ok)throw new RequestError(response.status,'owner_status_unavailable')
  const status=await response.json()
  if(typeof status?.initialized!=='boolean' || typeof status.protected!=='boolean')
    throw new Error('Invalid Primary Instance status.')
  detectedStatus=status
  return status
}
type Auth={csrf:string;sessionId:string;installationId?:string;ownerId?:string}
const storedAuth=():Auth|null=>JSON.parse(sessionStorage.getItem(authKey)??'null')
const scope=():ClientContext|null=>JSON.parse(sessionStorage.getItem(scopeKey)??'null')
function auth(){
  const a=storedAuth(),jar=localStorage.getItem(jarKey)
  return jar===null || jar===a?.sessionId ? a : null
}
export const hasPrimarySession=()=>{
  const a=auth(),binding=sessionStorage.getItem(bindingKey)
  return !!a && !!scope() && (binding===null || binding===a.sessionId)
}
export const hasPrimaryOwnerSession=()=>!!auth()
export const isPrimarySessionStorageEvent=(event:StorageEvent)=>event.key===jarKey || event.key===null
export function authenticatedDraftIdentity(){
  const current=auth()
  if(!current?.installationId || !current.ownerId)throw new Error('Draft ownership is unavailable.')
  return {installationId:current.installationId,ownerId:current.ownerId}
}
export function primaryDraftIdentity(owner:ClientContext){
  const current=scope()
  if(!hasPrimarySession() || held && !held.valid() ||
    current?.contextId!==owner.contextId || current.profileId!==owner.profileId || current.generation!==owner.generation)
    throw new Error('Draft ownership is unavailable.')
  return authenticatedDraftIdentity()
}
let epoch=0
// Check after every asynchronous body read and before using a delayed result.
// The shared marker is only a public session ID. The cookie authenticates the jar.
export function primaryFence(){
  const session=auth()?.sessionId,marker=localStorage.getItem(jarKey),context=sessionStorage.getItem(scopeKey),version=epoch
  const lease=held?.valid()?held:undefined
  return ()=>{
    if(marker!==localStorage.getItem(jarKey) || session!==auth()?.sessionId || context!==sessionStorage.getItem(scopeKey) || version!==epoch || lease && !lease.valid())
      throw new RequestError(409,'context_changed')
  }
}
type Lease={id:string;release:()=>void;valid:()=>boolean}
export class BrowserContextBusy extends Error {
  constructor(){super('Another tab owns the selected context.')}
}
let held:Lease|undefined
const contextLockPrefix='portfolio.context.'
async function claim(id:string):Promise<Lease|null>{
  if(held?.id===id && held.valid())return held
  return new Promise((resolve,reject)=>{
    void runBrowserLock(contextLockPrefix+id,true,async lock=>{
      if(!lock){resolve(null);return}
      await new Promise<void>(release=>resolve({id,release,valid:lock.valid}))
    }).catch(reject)
  })
}
function clearAuth(){
  epoch++
  sessionStorage.removeItem(authKey)
  sessionStorage.setItem(bindingKey,'')
  held?.release();held=undefined
}
function adopt(a:Auth){
  if(typeof a?.sessionId!=='string' || !a.sessionId || typeof a.csrf!=='string' || !a.csrf)
    throw new Error('Invalid browser session response.')
  if(storedAuth()?.sessionId!==a.sessionId){
    clearAuth()
    sessionStorage.removeItem(retryKey)
  }
  localStorage.setItem(jarKey,a.sessionId)
  sessionStorage.setItem(authKey,JSON.stringify(a))
}
function checkHeaders(response:Response,check:()=>void){
  try{check()}catch(error){
    void response.body?.cancel().catch(()=>{})
    throw error
  }
}
async function checkedBody<T>(read:()=>Promise<T>,check:()=>void){
  try{return await read()}finally{check()}
}
async function request<T>(path:string,method:string,body?:unknown,extra?:Headers){
  const headers=new Headers(extra)
  if(body!==undefined)headers.set('Content-Type','application/json')
  return send<T>(path,method,JSON.stringify(body),headers)
}
async function send<T>(path:string,method:string,body:BodyInit|undefined,headers:Headers,signal?:AbortSignal){
  const check=primaryFence(),current=auth()
  if(current)headers.set('X-Portfolio-CSRF',current.csrf)
  const response=await fetch(path,{method,body,headers,signal,cache:'no-store',credentials:'same-origin',redirect:'error'})
  checkHeaders(response,check)
  if(!response.ok){
    const error=await checkedBody(()=>response.json(),check)
    const passwordCheck=['/api/owner/revoke','/api/owner/password','/api/owner/certificate'].includes(path)
      || method==='PUT' && path==='/api/owner/policy'
      || method==='DELETE' && ['/api/owner/inactive-contexts','/api/profiles'].includes(path)
    if(response.status===401 && current && !passwordCheck && path!=='/api/owner/login' && path!=='/api/owner/browser-session')clearAuth()
    throw new RequestError(response.status,error.error)
  }
  if(response.status===204)return undefined as T
  return checkedBody<T>(()=>response.json(),check)
}
export const savedPrimaryContext=()=>scope()
const bootstrap=()=>request<Auth>('/api/owner/browser-session','POST',undefined,new Headers({'X-Portfolio-Tab':'open'}))
const loginLock='portfolio.owner-session'
export async function refreshPrimaryIdentity(){
  const current=auth()
  if(!current || current.installationId && current.ownerId)return
  await runBrowserLock(loginLock,false,async()=>{adopt(await bootstrap())})
}
export const setupOwner=(credential:string,password:string)=>request<void>('/api/owner/setup','POST',{credential,password})
export function coarseDeviceLabel(userAgent=navigator.userAgent){
  const browser=/Firefox|FxiOS/i.test(userAgent)?'Firefox':/Edg(?:e|A|iOS)?\//i.test(userAgent)?'Edge':
    /Chrom(?:e|ium)|CriOS/i.test(userAgent)?'Chrome':/Safari/i.test(userAgent)?'Safari':'Browser'
  const system=/Android/i.test(userAgent)?'Android':/iPad/i.test(userAgent)?'iPad':
    /iPhone/i.test(userAgent)?'iPhone':/iPod/i.test(userAgent)?'iPod':
    /Windows/i.test(userAgent)?'Windows':/Macintosh/i.test(userAgent)?(browser==='Safari'?'Mac/iPad':'macOS'):
    /CrOS/i.test(userAgent)?'ChromeOS':/Fedora/i.test(userAgent)?'Fedora Linux':/Linux/i.test(userAgent)?'Linux':''
  return system?`${browser} on ${system}`:browser
}
export function formatBrowserDevice(label?:string,description?:string){
  if(!label)return description ?? ''
  return description && label.trim().toLowerCase()!==description.trim().toLowerCase()
    ?`${label} · ${description}`:label
}
export function ownerLogin(password:string,remember=false,deviceLabel?:string){
  return runBrowserLock(loginLock,false,async()=>{
    let a:Auth
    let fresh=false
    try{a=await bootstrap()}
    catch(error){
      if(!(error instanceof RequestError && error.status===401 && ['session_required','authentication_required'].includes(error.message)))throw error
      // Bootstrap just confirmed the jar has no live session. Fence its old
      // responses even if the new cookie arrives but the login body is lost.
      localStorage.setItem(jarKey,'')
      a=await request<Auth>('/api/owner/login','POST',{password,remember:remember && window.location.protocol==='https:',deviceLabel})
      fresh=true
    }
    adopt(a)
    if(fresh)await restoreDeviceLabel(deviceLabel)
    return request<Profile[]>('/api/owner/profiles','GET')
  })
}
export async function primaryProfiles(){
  if(!auth())await runBrowserLock(loginLock,false,async()=>{adopt(await bootstrap())})
  return request<Profile[]>('/api/owner/profiles','GET')
}
function scopeHeaders(current:ClientContext){return new Headers({'X-Portfolio-Context':current.contextId,'X-Portfolio-Profile':current.profileId,'X-Portfolio-Generation':current.generation})}
async function activate(profileId:string|undefined,resumeId?:string){
  if(!auth())throw new RequestError(401,'session_required')
  const check=primaryFence()
  let lease:Lease|null=null
  try{
    if(resumeId){
      lease=await claim(resumeId)
      check()
      if(!lease)throw new BrowserContextBusy()
    }
    const next=resumeId
      ?await request<ClientContext>('/api/client-context/resume','POST',{contextId:resumeId,confirm:true})
      :await request<ClientContext>('/api/client-context','POST',{profileId})
    check()
    if(!next.contextId || !next.generation || !next.profileId || resumeId && next.contextId!==resumeId || profileId && next.profileId!==profileId)
      throw new RequestError(409,'context_changed')
    lease??=await claim(next.contextId)
    check()
    if(!lease)throw new BrowserContextBusy()
    sessionStorage.setItem(scopeKey,JSON.stringify(next))
    sessionStorage.setItem(bindingKey,auth()!.sessionId)
    epoch++
    if(held!==lease)held?.release()
    held=lease
    return next
  }finally{if(lease!==held)lease?.release()}
}
export async function selectPrimaryContext(profileId:string,recover=false){
  const prior=scope()
  if(recover && prior?.profileId!==profileId)throw new Error('No matching saved context.')
  return activate(profileId,recover?prior!.contextId:undefined)
}
export function resumeInactiveContext(contextId:string,profileId?:string){
  if(!contextId)throw new Error('Select a context to resume.')
  return activate(profileId,contextId)
}
export const inactiveContexts=()=>request<{contextId:string;profileId:string}[]>('/api/owner/inactive-contexts','GET')
export interface WorkLocation {
  projectId?:string;projectName?:string;workspaceId?:string;workspaceName?:string;focusId?:string;focusName?:string
}
export interface PreviousWork extends ClientContext,WorkLocation {
  profileName?:string;deviceLabel?:string;deviceDescription?:string;lastActivity?:string;available:boolean
}
export const previousWork=()=>request<PreviousWork[]>('/api/owner/work','GET')
export async function browserWorkLocks(){
  const busy=await heldBrowserLocks(contextLockPrefix)
  const own=held?.valid()?held.id:undefined
  if(own)busy.delete(own)
  return {busy,own}
}
export function writePreviousLocation(location:WorkLocation){
  const current=scope()
  if(!hasPrimarySession() || !current)throw new RequestError(401,'session_required')
  return request<void>('/api/client-context/work','PUT',location,scopeHeaders(current))
}
export async function parkPrimaryContext(){
  const current=scope()
  if(!current || !hasPrimarySession())throw new RequestError(401,'session_required')
  const check=primaryFence()
  await request<void>('/api/client-context/park','POST',undefined,scopeHeaders(current))
  check()
  requirePrimaryReselection()
  held?.release()
  held=undefined
}
export async function forgetInactiveContext(contextId:string,password:string,discardLocal?:()=>boolean){
  if(held?.id===contextId)throw new BrowserContextBusy()
  const check=primaryFence()
  const lease=await claim(contextId)
  try{
    check()
    if(!lease)throw new BrowserContextBusy()
    await request<void>('/api/owner/inactive-contexts','DELETE',{contextId,password})
    check()
    if(scope()?.contextId===contextId){
      epoch++
      sessionStorage.removeItem(scopeKey)
      sessionStorage.removeItem(bindingKey)
    }
    return discardLocal?.() ?? true
  }finally{lease?.release()}
}
let preparing:Promise<boolean>|undefined
export async function preparePrimaryTab(){
  if(!hasPrimarySession())return false
  const current=scope()!
  if(held?.id===current.contextId){
    if(held.valid())return true
    held.release()
    held=undefined
    requirePrimaryReselection()
    throw new RequestError(409,'context_changed')
  }
  if(preparing)return preparing
  const check=primaryFence()
  preparing=(async()=>{
    const lease=await claim(current.contextId)
    try{check()}catch(error){if(lease!==held)lease?.release();throw error}
    if(!lease){
      if(!navigator.locks)throw new BrowserContextBusy()
      await activate(current.profileId)
    }
    else{held?.release();held=lease}
    return true
  })().finally(()=>{preparing=undefined})
  return preparing
}
export async function switchPrimaryProfile(profileId:string){
  const check=primaryFence()
  if(!await preparePrimaryTab())throw new RequestError(401,'session_required')
  check()
  const prior=scope()!
  const next=await request<ClientContext>('/api/client-context/select','POST',{profileId},scopeHeaders(prior))
  check()
  if(next.contextId!==prior.contextId || next.profileId!==profileId || !next.generation)throw new RequestError(409,'context_changed')
  epoch++
  sessionStorage.setItem(scopeKey,JSON.stringify(next))
  return next
}
export interface OwnerSession {id:string;current:boolean;created:string;expires:string;deviceLabel?:string;deviceDescription?:string}
export const ownerSessions=()=>request<OwnerSession[]>('/api/owner/sessions','GET')
function devicePreferenceKey(){
  const {installationId,ownerId}=authenticatedDraftIdentity()
  return 'portfolio.primary.device-label.'+JSON.stringify([installationId,ownerId])
}
async function restoreDeviceLabel(defaultLabel:string|undefined){
  let label:string|null
  try{label=localStorage.getItem(devicePreferenceKey())}catch{return}
  if(!label || label===defaultLabel || [...label].length>80)return
  try{await request<void>('/api/owner/device','POST',{deviceLabel:label})}
  catch(err){if(err instanceof RequestError && (err.status===401 || err.message==='context_changed'))throw err}
}
export async function renameOwnerDevice(deviceLabel:string){
  const check=primaryFence()
  await request<void>('/api/owner/device','POST',{deviceLabel})
  check()
  try{localStorage.setItem(devicePreferenceKey(),deviceLabel)}catch{/* The host already accepted the label. */}
}
export interface OwnerPolicy {httpHours:number;protectedHours:number;rememberedHours:number}
export const ownerPolicy=()=>request<OwnerPolicy>('/api/owner/policy','GET')
export const saveOwnerPolicy=(password:string,policy:OwnerPolicy)=>request<void>('/api/owner/policy','PUT',{password,...policy})
export interface OwnerConnectivity {https:boolean;origin:string;expires?:string;certificateFingerprint?:string;replace:boolean}
export const ownerConnectivity=()=>request<OwnerConnectivity>('/api/owner/connectivity','GET')
export const stageOwnerCertificate=(password:string,chain:string,key:string)=>request<void>('/api/owner/certificate','POST',{password,chain,key})
export const ownerDiagnostics=()=>request<unknown>('/api/owner/diagnostics','GET')
function endSession(){
  localStorage.setItem(jarKey,'')
  clearAuth()
  sessionStorage.removeItem(retryKey)
}
export function changeOwnerPassword(password:string,newPassword:string){
  const check=primaryFence()
  return runBrowserLock(loginLock,false,async()=>{
    check()
    await request<void>('/api/owner/password','POST',{password,newPassword})
    check()
    endSession()
  })
}
export async function revokeOwnerSession(password:string,sessionId:string,all=false){
  const revoke=()=>request<void>('/api/owner/revoke','POST',{password,sessionId,all})
  if(!all && auth()?.sessionId!==sessionId)return revoke()
  const check=primaryFence()
  await runBrowserLock(loginLock,false,async()=>{
    check()
    await revoke()
    check()
    endSession()
  })
}
export function requirePrimaryReselection(){
  epoch++
  sessionStorage.setItem(bindingKey,'')
}
export function primaryLogout(){
  const check=primaryFence()
  return runBrowserLock(loginLock,false,async()=>{
    check()
    await request<void>('/api/owner/session','DELETE')
    endSession()
  })
}

// Keep native JSON retry eligibility aligned with localhttp.nativeCommand.
// Profile administration has separate handlers outside the native dispatcher.
function needsRetryKey(path:string,method:string,body:unknown){
  if(method==='GET')return false
  const command=body as {action?:string;discard?:boolean}|null|undefined
  switch(path){
    case '/api/profile':
    case '/api/workspaces/viewport':
    case '/api/projects/launch':
    case '/api/v1/focus/composition':
    case '/api/v1/focus/detail':
    case '/api/v1/focus/receipt':
    case '/api/v1/focus/chart-projection':
    case '/api/v1/focus/sheet-page':
    case '/api/sources/search':
    case '/api/sources/resolve':
    case '/api/sources/file':
      return false
    case '/api/profiles':
      return method==='POST'
    case '/api/projects/return':
    case '/api/work-target':
      return command?.discard===true
    case '/api/workspaces/ink':
    case '/api/notification-policy':
      return method==='PUT'
    case '/api/workspaces':
    case '/api/sources/relationships':
    case '/api/sources/links':
    case '/api/timer':
      return command?.action!=='select' && command?.action!=='list' && command?.action!=='inspect'
    default:
      return true
  }
}

interface Pending {fingerprint:string;id:string;keyed?:true}
function pending():Pending[]{return JSON.parse(sessionStorage.getItem(retryKey)??'[]')}
async function retryDigest(input:Uint8Array<ArrayBuffer>|Blob,signal?:AbortSignal){
  const check=primaryFence()
  if(window.location.protocol==='https:'){
    const bytes=input instanceof Blob?await input.arrayBuffer():input
    check()
    const digest=await crypto.subtle.digest('SHA-256',bytes)
    check()
    return Array.from(new Uint8Array(digest),byte=>byte.toString(16).padStart(2,'0')).join('')
  }
  if(navigator.onLine===false)throw new TypeError('Reconnect to Primary Instance before submitting changes.')
  const {sha256}=await send<{sha256:string}>('/api/owner/retry-digest','POST',input,
    new Headers({'Content-Type':'application/octet-stream'}),signal)
  check()
  if(typeof sha256!=='string' || !/^[a-f0-9]{64}$/.test(sha256))
    throw new RequestError(503,'retry_digest_unavailable')
  return sha256
}
async function retryFingerprint(current:ClientContext,path:string,method:string,body:unknown,signal?:AbortSignal){
  const bytes=new TextEncoder().encode(JSON.stringify([auth()?.sessionId,current,path,method,body]))
  return retryDigest(bytes,signal)
}
async function reserve(current:ClientContext,path:string,method:string,body:unknown,signal?:AbortSignal){
  const check=primaryFence()
  const fingerprint=await retryFingerprint(current,path,method,body,signal)
  check()
  const entries=pending()
  const existing=entries.find(e=>e.fingerprint===fingerprint)
  if(existing)return existing
  if(entries.length>=64)throw new Error('Review outstanding requests before sending more changes.')
  const entry:Pending={fingerprint,id:browserUUID(),keyed:true}
  sessionStorage.setItem(retryKey,JSON.stringify([...entries,entry]))
  return entry
}
function finish(entry?:Pending){
  if(entry)sessionStorage.setItem(retryKey,JSON.stringify(pending().filter(e=>e.id!==entry.id)))
}
export async function primaryJSON<T>(path:string,method:string,body?:unknown,extra?:Headers){
  const check=primaryFence()
  if(!await preparePrimaryTab())throw new RequestError(401,'session_required')
  check()
  const current=scope()!,headers=scopeHeaders(current)
  extra?.forEach((value,key)=>{if(!headers.has(key))headers.set(key,value)})
  let entry:Pending|undefined
  if(needsRetryKey(path,method,body)){
    entry=await reserve(current,path,method,body)
  }else if(method!=='GET' && pending().some(item=>!item.keyed)){
    // Older tabs could reserve a key for this exact read or navigation. Retire
    // only a matching entry and preserve all uncertain mutation identities.
    const fingerprint=await retryFingerprint(current,path,method,body)
    check()
    finish(pending().find(item=>!item.keyed && item.fingerprint===fingerprint))
  }
  check()
  if(entry)headers.set('Idempotency-Key',entry.id)
  try{
    const result=await request<T>(path,method,body,headers)
    check()
    finish(entry)
    return result
  }catch(err){
    if(err instanceof RequestError && err.status<500 && err.message!=='context_changed')finish(entry)
    throw err
  }
}
export const primaryChanges=(after:number)=>primaryJSON<{cursor:number;changed:boolean;gap:boolean;replacementPreview:boolean}>('/api/changes','GET',undefined,new Headers({'X-Portfolio-Cursor':String(after)}))

export async function primaryTransfer<T>(path:string,method:string,body:BodyInit|undefined,contentType:string|undefined,read:(response:Response)=>Promise<T>,signal?:AbortSignal){
  const check=primaryFence()
  if(!await preparePrimaryTab())throw new RequestError(401,'session_required')
  check()
  const current=scope()!,headers=scopeHeaders(current)
  headers.set('X-Portfolio-CSRF',auth()!.csrf)
  if(contentType)headers.set('Content-Type',contentType)
  let entry:Pending|undefined
  if(path.startsWith('/api/media/import?') && body instanceof Blob){
    if(body.size>16*1024*1024)throw new RequestError(413,'capacity_exceeded')
    const hash=await retryDigest(body,signal)
    check()
    entry=await reserve(current,path,method,hash,signal)
    headers.set('Idempotency-Key',entry.id)
  }
  check()
  const response=await fetch(path,{method,headers,body,signal,credentials:'same-origin',redirect:'error',cache:'no-store'})
  checkHeaders(response,check)
  if(!response.ok){
    const error=await checkedBody(()=>response.json(),check)
    const freshPassword=path==='/api/recovery/restore' || path==='/api/recovery/rollback' || path==='/api/profiles' && method==='DELETE'
    if(response.status===401 && (error.error==='session_required' || error.error==='authentication_required' && !freshPassword))clearAuth()
    if(response.status<500)finish(entry)
    throw new RequestError(response.status,error.error)
  }
  const result=await checkedBody(()=>read(response),check)
  check()
  finish(entry)
  return result
}
