// SPDX-License-Identifier: Apache-2.0
import type {ClientContext} from './api'
import {authenticatedDraftIdentity,isPrimary,primaryDraftIdentity} from './primary-client.ts'

export type DraftStorage = Pick<Storage,'getItem'|'setItem'|'removeItem'|'key'|'length'>
const prefix='portfolio.browser-drafts.v1/'
const ttl=30*24*60*60*1000
const maxRecord=512*1024
const maxTotal=2*1024*1024

function expiry(value:string){
  const separator=value.indexOf('\n')
  const timestamp=Number(value.slice(0,separator))
  if(separator<1 || !Number.isSafeInteger(timestamp) || timestamp<=0)throw new Error('Unreadable browser draft.')
  return {timestamp,value:value.slice(separator+1)}
}

type DraftWork = Pick<ClientContext,'contextId'|'profileId'>
function workPrefix(work:DraftWork){
  const {installationId,ownerId}=authenticatedDraftIdentity()
  return prefix+JSON.stringify([installationId,ownerId,work.profileId,work.contextId]).slice(0,-1)+','
}

export function previousWorkHasLocalDrafts(work:DraftWork){
  try{
    const namespace=workPrefix(work)
    const storage=window.localStorage
    for(let i=0;i<storage.length;i++){
      const key=storage.key(i)
      if(!key?.startsWith(namespace))continue
      const value=storage.getItem(key)
      if(value!==null && expiry(value).timestamp>Date.now())return true
    }
  }catch{/* Draft storage or owner identity may be unavailable. */}
  return false
}

export function discardPreviousWorkDrafts(work:DraftWork){
  try{
    const namespace=workPrefix(work)
    const storage=window.localStorage
    const matches:string[]=[]
    for(let i=0;i<storage.length;i++){
      const key=storage.key(i)
      if(key?.startsWith(namespace))matches.push(key)
    }
    for(const key of matches)storage.removeItem(key)
    return true
  }catch{return false}
}

export function createPersistentDraftStorage(owner:ClientContext,namespace:string):DraftStorage{
  if(!isPrimary())return window.sessionStorage
  if(!/^[a-z-]{1,32}$/.test(namespace))throw new Error('Invalid draft namespace.')
  const {installationId,ownerId}=primaryDraftIdentity(owner)
  const scope=JSON.stringify([installationId,ownerId,owner.profileId,owner.contextId,namespace])
  const root=prefix+scope+'/'
  const storage=window.localStorage

  function verify(){
    const identity=primaryDraftIdentity(owner)
    if(identity.installationId!==installationId || identity.ownerId!==ownerId)throw new Error('Draft ownership changed.')
  }

  function keys(){
    verify()
    const found:string[]=[]
    for(let i=0;i<storage.length;i++){
      const key=storage.key(i)
      if(key?.startsWith(root))found.push(key.slice(root.length))
    }
    return found
  }

  return {
    get length(){return keys().length},
    key:index=>keys()[index] ?? null,
    getItem(key){
      verify()
      const entry=storage.getItem(root+key)
      if(entry===null)return null
      const {timestamp,value}=expiry(entry)
      if(timestamp>Date.now())return value
      storage.removeItem(root+key)
      return null
    },
    setItem(key,value){
      verify()
      const fullKey=root+key
      const next=String(Date.now()+ttl)+'\n'+value
      const size=2*(fullKey.length+next.length)
      if(size>maxRecord)throw new Error('Browser draft exceeds its size limit.')
      let total=size
      const expired:string[]=[]
      for(let i=0;i<storage.length;i++){
        const existing=storage.key(i)
        if(!existing?.startsWith(prefix) || existing===fullKey)continue
        const row=storage.getItem(existing)
        if(row===null)continue
        try{
          if(expiry(row).timestamp<=Date.now()){expired.push(existing);continue}
        }catch{/* Count unreadable entries without removing them. */}
        total+=2*(existing.length+row.length)
      }
      if(total>maxTotal)throw new Error('Browser draft storage is full.')
      for(const existing of expired){
        const row=storage.getItem(existing)
        if(row!==null && expiry(row).timestamp<=Date.now())storage.removeItem(existing)
      }
      storage.setItem(fullKey,next)
    },
    removeItem(key){
      verify()
      storage.removeItem(root+key)
    },
  }
}
