import {sourceOption} from './text-format'
import {getContext} from 'svelte'
import {readSources,resolveSources,RequestError} from './api'
import type {NativeSource,SourceResolution} from './focus-contract'

export const sourceContext=Symbol('Project sources')
export interface ProjectSources {
  profileId?:()=>string
  expired?:()=>void
  option:(source:NativeSource)=>string
  all?:()=>NativeSource[]|undefined
  choices:()=>NativeSource[]
  resolved:()=>SourceResolution[]
  observe:(ids:string[])=>(()=>void) | void
}

// One profile-scoped catalog is shared by the three presentations. The consumers
// register reference IDs, including IDs in a draft that has never been saved.
export class SourceCatalog implements ProjectSources {
  private catalog=$state<NativeSource[]>([])
  private loaded=$state(false)
  all=()=>this.loaded ? this.catalog : undefined
  private records=$state<SourceResolution[]>([])
  private ids=new Map<string,number>()
  private listVersion=0
  private resolutionVersion=0
  private scheduled=false

  constructor(readonly expired:()=>void,private list=readSources,private resolve=resolveSources,readonly profileId=()=>''){}
  option=(source:NativeSource)=>sourceOption(source,this.catalog)
  choices=()=>this.catalog.filter(s=>['entity','attribute','file'].includes(s.kind))
  resolved=()=>this.records
  observe(ids:string[]){
    const unique=new Set(ids),count=this.ids.size
    for(const id of unique)this.ids.set(id,(this.ids.get(id) ?? 0)+1)
    if(this.ids.size!==count)this.schedule()
    return ()=>{
      const count=this.ids.size
      for(const id of unique){
        const left=(this.ids.get(id) ?? 0)-1
        if(left<=0)this.ids.delete(id)
        else this.ids.set(id,left)
      }
      if(this.ids.size!==count)this.schedule()
    }
  }
  private schedule(){
    if(this.scheduled)return
    this.scheduled=true
    queueMicrotask(()=>{
      if(!this.scheduled)return
      this.scheduled=false
      void this.refreshReferences()
    })
  }
  clear(){
    this.listVersion++;this.resolutionVersion++
    this.loaded=false;this.catalog=[];this.records=[];this.ids.clear();this.scheduled=false
  }
  private async refreshReferences(){
    const version=++this.resolutionVersion,ids=[...this.ids.keys()]
    const result:SourceResolution[]=[]
    try{
      for(let i=0;i<ids.length;i+=64){
        result.push(...await this.resolve(ids.slice(i,i+64)))
        if(version!==this.resolutionVersion)return
      }
      this.records=result
    }catch(error){
      if(version!==this.resolutionVersion)return
      this.records=ids.map(id=>({id,status:'unavailable'}))
      if(error instanceof RequestError && error.status===401)this.expired()
    }
  }
  async refresh(){
    const version=++this.listVersion
    const references=this.refreshReferences()
    try{
      const catalog=await this.list()
      if(version===this.listVersion){this.catalog=catalog ?? [];this.loaded=true}
    }catch(error){
      if(version!==this.listVersion)return
      this.catalog=[];this.loaded=false
      if(error instanceof RequestError && error.status===401)this.expired()
    }
    await references
  }
}

export function projectSources():ProjectSources{
  return getContext<ProjectSources>(sourceContext) ?? {option:s=>s.name,choices:()=>[],resolved:()=>[],observe:()=>{}}
}
