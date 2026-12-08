import type {NativeSource} from './focus-contract.ts'

export type ManagedRow=Pick<NativeSource,'id'|'name'|'kind'|'revision'|'parentId'>

export function managedFolders(rows:ManagedRow[]){
  const folders=new Map(rows.filter(row=>row.kind==='folder').map(row=>[row.id,row]))

  function folderPath(id:string){
    const path:ManagedRow[]=[]
    const seen=new Set<string>()
    while(id){
      const folder=folders.get(id)
      if(!folder || seen.has(id))return undefined
      seen.add(id)
      path.unshift(folder)
      id=folder.parentId ?? ''
    }
    return path
  }
  function pathLabel(id:string){
    const path=folderPath(id)
    return path ? ['Managed files',...path.map(folder=>folder.name)].join(' › ') : 'Unavailable folder'
  }
  function destinations(exclude=''){
    return [...folders.values()].flatMap(folder=>{
      const path=folderPath(folder.id)
      return path && !path.some(segment=>segment.id===exclude)
        ? [{id:folder.id,label:pathLabel(folder.id)}] : []
    })
  }
  function move(target:ManagedRow,parentId:string){
    const current=rows.find(row=>row.id===target.id)
    if(!current || current.revision!==target.revision || !['file','folder'].includes(current.kind))return
    if(parentId===(current.parentId ?? ''))return
    if(parentId && !destinations(current.id).some(folder=>folder.id===parentId))return
    return {action:'move' as const,id:current.id,revision:current.revision,parentId}
  }
  function nonempty(id:string){return rows.some(row=>row.parentId===id && (row.kind==='file' || row.kind==='folder'))}
  return {pathLabel,destinations,move,nonempty}
}
