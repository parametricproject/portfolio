import type {SourceLink} from './api'
import type {WorkTarget} from './focus-contract'

export function managedWorkTarget(sourceId: string, reference: SourceLink): WorkTarget | undefined {
  const {context, missing, targetId, projectId, workspaceId, focusId, ownerId} = reference
  if (context !== 'project' || missing || reference.targetKind !== 'file' || targetId !== sourceId ||
      !projectId || !workspaceId || !focusId || !ownerId) return
  return {projectId, workspaceId, focusId, elementId: ownerId, itemId: ''}
}
