import type {DirectoryTree,DirectoryEntry} from './api'
import type {Entry} from './navigation'

// The API returns sibling order. Compute row positions once per snapshot and
// follow immutable parent IDs when restoring a location after a mutation.
export function directoryIndex(tree:DirectoryTree) {
  const roots:Entry[]=[]
  const nodes=new Map<string,{tile:Entry;record:DirectoryEntry;index:number}>()
  for(const record of tree.entries) {
    nodes.set(record.id,{record,index:0,tile:{id:record.id,label:record.label,children:record.kind==='directory'?[]:undefined}})
  }
  for(const node of nodes.values()) {
    const siblings=node.record.parent ? nodes.get(node.record.parent)!.tile.children! : roots
    node.index=siblings.length
    siblings.push(node.tile)
  }
  function path(id:string) {
    const indices:number[]=[]
    let node=nodes.get(id)
    while(node) {
      indices.push(node.index)
      node=nodes.get(node.record.parent)
    }
    return indices.reverse()
  }
  return {roots,nodes,path}
}

export function experienceIndex(tree:DirectoryTree,scope:'notes'|'skills'|'interests') {
  const entries=scope==='notes'?tree.entries.filter(e=>e.kind==='directory'):tree.entries
  const index=directoryIndex({...tree,entries})
  for(const node of index.nodes.values())node.tile.icon=node.record.kind
  return index
}

export type DirectoryIndex=ReturnType<typeof directoryIndex>
export interface Cursor {id:string;parents:string[];row:number}
export function restore(cursor:Cursor,tree:DirectoryIndex) {
  if(tree.nodes.has(cursor.id)) return tree.path(cursor.id)
  for(let i=cursor.parents.length-1;i>=0;i--){
    const id=cursor.parents[i]
    const children=tree.nodes.get(id)?.tile.children
    if(children)return [...tree.path(id),Math.max(0,Math.min(cursor.row,children.length-1))]
  }
  return [Math.max(0,Math.min(cursor.row,tree.roots.length-1))]
}
export function externalHref(value:string) {
  if (!/^https?:\/\//i.test(value) || /[\s\\\x00-\x1f\x7f]/u.test(value)) return undefined
  try {
    const u=new URL(value)
    if((u.protocol==='https:'||u.protocol==='http:') && !u.username && !u.password) return u.href
  } catch { /* An invalid stored value has no open action. */ }
  return undefined
}

// Notes edits survive unrelated tree revisions. Compare the edited record
// independently so a fresh tree revision cannot authorize a stale draft.
export function noteVersion(record:DirectoryEntry|undefined){
  if(record?.kind==='text')return JSON.stringify([record.id,record.parent,record.label,record.body,record.modifiedAt])
}
