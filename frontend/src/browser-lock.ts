// SPDX-License-Identifier: Apache-2.0
import {browserUUID} from './browser-uuid.ts'

type BrowserLease = {valid:()=>boolean}
type LeaseRow = {token:string;until:number}
export const browserLockExpirySeconds = 90
const leaseDuration = browserLockExpirySeconds*1000
const renewInterval = 10_000

function openLocks():Promise<IDBDatabase>{
  return new Promise((resolve,reject)=>{
    const request=indexedDB.open('portfolio.browser-locks.v1',1)
    request.onupgradeneeded=()=>request.result.createObjectStore('leases')
    request.onsuccess=()=>resolve(request.result)
    request.onerror=()=>reject(request.error)
    request.onblocked=()=>reject(new Error('Browser lock storage is blocked.'))
  })
}

export async function heldBrowserLocks(prefix:string):Promise<Set<string>>{
  if(navigator.locks){
    const state=await navigator.locks.query?.()
    return new Set(state?.held?.flatMap(lock=>lock.name?.startsWith(prefix)?[lock.name.slice(prefix.length)]:[]))
  }
  const db=await openLocks()
  try{
    return await new Promise((resolve,reject)=>{
      const transaction=db.transaction('leases','readonly')
      const request=transaction.objectStore('leases').openCursor()
      const names=new Set<string>()
      const now=Date.now()
      request.onsuccess=()=>{
        const cursor=request.result
        if(!cursor)return
        if(typeof cursor.key==='string' && cursor.key.startsWith(prefix) && cursor.value?.until>now)
          names.add(cursor.key.slice(prefix.length))
        cursor.continue()
      }
      transaction.oncomplete=()=>resolve(names)
      transaction.onabort=()=>reject(transaction.error ?? new Error('Browser lock storage is unavailable.'))
    })
  }finally{db.close()}
}

function revise(db:IDBDatabase,name:string,change:(row:LeaseRow|undefined)=>LeaseRow|null|undefined):Promise<number>{
  return new Promise((resolve,reject)=>{
    const transaction=db.transaction('leases','readwrite')
    const store=transaction.objectStore('leases')
    const read=store.get(name)
    let expires=0
    read.onsuccess=()=>{
      const row=change(read.result)
      if(row===null)store.delete(name)
      else if(row){
        expires=row.until
        store.put(row,name)
      }
    }
    transaction.oncomplete=()=>resolve(expires)
    transaction.onabort=()=>reject(transaction.error ?? new Error('Browser lock storage is unavailable.'))
  })
}

export async function runBrowserLock<T>(name:string,immediate:boolean,run:(lease:BrowserLease|null)=>T|Promise<T>):Promise<T>{
  if(navigator.locks){
    const use=(lock:Lock|null)=>run(lock && {valid:()=>true})
    return immediate?navigator.locks.request(name,{ifAvailable:true},use):navigator.locks.request(name,use)
  }
  const db=await openLocks()
  const token=browserUUID()
  let renew:ReturnType<typeof setInterval>|undefined
  let until=0
  let pageLeft=false
  function releaseOnDeparture(){
    pageLeft=true
    if(renew)clearInterval(renew)
    void revise(db,name,row=>row?.token===token?null:undefined).catch(()=>{})
  }
  try{
    const deadline=Date.now()+10_000
    do{
      until=await revise(db,name,row=>!row || row.until<=Date.now()?{token,until:Date.now()+leaseDuration}:undefined)
      if(until)break
      if(immediate)return await run(null)
      await new Promise(resolve=>setTimeout(resolve,100))
    }while(Date.now()<deadline)
    if(!until)throw new Error('Another tab is using this browser lock.')
    window.addEventListener('pagehide',releaseOnDeparture)
    renew=setInterval(()=>{
      void revise(db,name,row=>row?.token===token && row.until>Date.now()?{token,until:Date.now()+leaseDuration}:undefined)
        .then(value=>{until=value},()=>{until=0})
    },renewInterval)
    return await run({valid:()=>!pageLeft && Date.now()<until})
  }finally{
    window.removeEventListener('pagehide',releaseOnDeparture)
    if(renew)clearInterval(renew)
    try{if(until)await revise(db,name,row=>row?.token===token?null:undefined)}
    finally{db.close()}
  }
}
