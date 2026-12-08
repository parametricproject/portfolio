export interface ManagedSourceQuery {
  kind: 'managed'
  text?: string
  offset: number
  limit: number
}

export interface EntityRelationship {
  id: string
  sourceId: string
  targetId: string
  name: string
  revision: number
  sourceMissing: boolean
  targetMissing: boolean
}

export type RelationshipChange =
  | {action: 'create'; sourceId: string; targetId: string; sourceRevision: number; targetRevision: number; name: string}
  | {action: 'update'; id: string; revision: number; sourceRevision: number; targetRevision: number; name: string}
  | {action: 'delete'; id: string; revision: number}
