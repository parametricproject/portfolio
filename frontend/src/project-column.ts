import type {ProjectSnapshot} from './api.ts'
import {directoryIndex} from './directories.ts'

export type ProjectFolder = NonNullable<ProjectSnapshot['folders']>[number]

export function projectColumn(snapshot:ProjectSnapshot){
  const folders=snapshot.folders ?? []
  const projects=new Map(snapshot.projects.map(project=>[project.id,project]))
  const folderById=new Map(folders.map(folder=>[folder.id,folder]))
  const index=directoryIndex({revision:0,entries:[
    ...folders.map(folder=>({id:folder.id,parent:folder.parentId,label:folder.name,body:'',kind:'directory' as const})),
    ...[...projects.values()].map(project=>({id:project.id,parent:project.folderId ?? '',label:project.name,body:'',kind:'text' as const}))
  ]})
  for(const node of index.nodes.values())node.tile.icon=node.record.kind==='directory'?'directory':'project'
  return {...index,projects,folderById}
}

export function projectDestinations(folders:Map<string,ProjectFolder>, excluded:string){
  return [...folders.values()].flatMap(folder=>{
    const names:string[]=[]
    for(let ancestor:ProjectFolder|undefined=folder;ancestor;ancestor=folders.get(ancestor.parentId)){
      if(ancestor.id===excluded)return []
      names.unshift(ancestor.name)
    }
    return [{id:folder.id,label:names.join(' › ')}]
  })
}
