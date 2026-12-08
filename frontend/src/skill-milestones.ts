import type {DirectoryEntry,DirectoryTree} from './api.ts'
import type {MilestoneProjection} from './focus-contract.ts'
import type {Cursor} from './directories.ts'

export function withMilestoneLabels(tree:DirectoryTree,projections:MilestoneProjection[]|null):DirectoryTree{
  const byId=new Map(projections?.map(row=>[row.elementId,row]))
  return {...tree,entries:tree.entries.map(entry=>entry.kind==='milestone'
    ? {...entry,label:byId.get(entry.body)?.title ?? (projections ? 'Missing Milestone' : 'Milestone')}
    : entry)}
}

export function milestoneForEntry(entry:DirectoryEntry|undefined,projections:MilestoneProjection[]|null){
  if(entry?.kind==='milestone')return projections?.find(row=>row.elementId===entry.body)
}

// Single transient return destination. Never persisted or reused by another profile.
export function skillReturnContext(){
  let pending:{profile:string;cursor:Cursor}|undefined
  return {
    remember(profile:string,cursor:Cursor){pending={profile,cursor}},
    take(profile:string){
      const saved=pending
      pending=undefined
      return saved?.profile===profile?saved.cursor:undefined
    },
    clear(){pending=undefined}
  }
}
export const skillReturn=skillReturnContext()
