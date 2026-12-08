import {mediaV1} from './api.ts'
export type Preview={bitmap:ImageBitmap;width:number;height:number}
type Entry={controller:AbortController;users:number;ready?:Preview;promise:Promise<Preview>;stale:boolean}

// The Project owns this cache. Consumers lease a bitmap only while painting.
export class ImagePreviews{
  private entries=new Map<string,Entry>()
  private retired=new Set<Entry>()
  private tail:Promise<void>=Promise.resolve()
  private load:typeof mediaV1.preview
  private decode:(blob:Blob)=>Promise<ImageBitmap>
  private budget:number
  private owner:()=>string
  private scope?:string
  private disposed=false
  constructor(load=mediaV1.preview,decode=(blob:Blob)=>createImageBitmap(blob),budget=32*1024*1024,owner=()=>"local"){
    this.load=load;this.decode=decode;this.budget=budget;this.owner=owner
  }
  syncOwner(){
    const scope=this.owner()
    if(this.scope!==scope){
      this.clear(true)
      this.scope=scope
    }
    return scope
  }
  dispose(){this.disposed=true;this.clear(true)}
  acquire(id:string,revision=0){
    const scope=this.syncOwner()
    const current=()=>!this.disposed && !!scope && scope===this.owner()
    const assertCurrent=()=>{if(!current())throw Error('Image context changed.')}
    const key=id+':'+revision
    let entry=this.entries.get(key)
    if(!entry){
      const controller=new AbortController()
      const fresh:Entry={controller,users:0,stale:false,promise:this.tail.then(async()=>{
        assertCurrent()
        controller.signal.throwIfAborted()
        const raw=await this.load(id,controller.signal)
        assertCurrent()
        controller.signal.throwIfAborted()
        if(![raw.width,raw.height].every(n=>Number.isInteger(n)&&n>0))throw new Error('Invalid oriented image dimensions')
        const bitmap=await this.decode(raw.blob)
        if(!current() || controller.signal.aborted){bitmap.close();assertCurrent();controller.signal.throwIfAborted()}
        return fresh.ready={bitmap,width:raw.width,height:raw.height}
      })}
      this.tail=fresh.promise.then(()=>{},()=>{if(this.entries.get(key)===fresh)this.entries.delete(key)})
      entry=fresh
    }
    this.entries.delete(key);this.entries.set(key,entry)
    const value=entry
    value.users++
    let released=false
    return {ready:value.promise,current:()=>current() && !value.stale,release:()=>{
      if(released)return
      released=true;value.users--
      if(!value.users && (value.stale || !value.ready)){
        value.controller.abort()
        value.ready?.bitmap.close()
        this.retired.delete(value)
        if(this.entries.get(key)===value)this.entries.delete(key)
      }
      this.trim()
    }}
  }
  private trim(limit=this.budget){
    let used=0
    for(const e of this.entries.values())if(e.ready)used+=e.ready.bitmap.width*e.ready.bitmap.height*4
    for(const [key,e] of this.entries){
      if(used<=limit)break
      if(e.users || !e.ready)continue
      used-=e.ready.bitmap.width*e.ready.bitmap.height*4
      e.ready.bitmap.close();this.entries.delete(key)
    }
  }
  evictUnused(){this.trim(0)}
  clear(retire=false){
    if(retire){
      for(const e of this.retired){e.ready?.bitmap.close();e.ready=undefined}
      this.retired.clear()
    }
    for(const e of this.entries.values()){
      e.stale=true;e.controller.abort()
      if(retire || !e.users){e.ready?.bitmap.close();e.ready=undefined}
      else if(e.ready)this.retired.add(e)
    }
    this.entries.clear()
  }
}
export const imageContext=Symbol('Project image previews')
