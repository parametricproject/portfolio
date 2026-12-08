import type {ClientContext} from './api'

export interface StoredQuickNote extends ClientContext {
  version: 1
  kind: 'quick-note'
  destination: string
  baseRevision: number
  body: string
  uncertain: boolean
}

export const quickNoteDraftKey = 'portfolio.quick-note-drafts.v1'
const maxNotes = 8
const maxStorageLength = 128 * 1024
const maxNoteLength = 8192

type TabStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

function validID(value: unknown): value is string {
  return typeof value === 'string' && value.length > 0 && value.length <= 128
}

export function isQuickNoteContext(value: unknown): value is ClientContext {
  if (!value || typeof value !== 'object') return false
  const context = value as Partial<ClientContext>
  return validID(context.contextId) && validID(context.profileId) && validID(context.generation)
}

function validNote(value: unknown): value is StoredQuickNote {
  if (!isQuickNoteContext(value)) return false
  const note = value as Partial<StoredQuickNote>
  return note.version === 1 && note.kind === 'quick-note' &&
    (note.destination === '' || validID(note.destination)) &&
    typeof note.baseRevision === 'number' && Number.isSafeInteger(note.baseRevision) && note.baseRevision >= 0 &&
    typeof note.body === 'string' && note.body.length > 0 && note.body.length <= maxNoteLength &&
    typeof note.uncertain === 'boolean'
}

function readDrafts(storage: TabStorage): StoredQuickNote[] {
  const raw = storage.getItem(quickNoteDraftKey)
  if (raw === null) return []
  if (raw.length > maxStorageLength) throw new Error('Quick Note draft storage exceeds its limit')
  const drafts: unknown = JSON.parse(raw)
  if (!Array.isArray(drafts) || drafts.length > maxNotes || !drafts.every(validNote)) {
    throw new Error('Unreadable Quick Note draft storage')
  }
  return drafts.map(copyDraft)
}

function copyDraft({version, kind, contextId, profileId, generation, destination, baseRevision, body, uncertain}: StoredQuickNote): StoredQuickNote {
  return {version, kind, contextId, profileId, generation, destination, baseRevision, body, uncertain}
}

function ownedBy(note: StoredQuickNote, owner: ClientContext) {
  return note.contextId === owner.contextId && note.profileId === owner.profileId
}

export function readQuickNoteDraft(storage: TabStorage, owner: ClientContext) {
  return readDrafts(storage).find(note => ownedBy(note, owner))
}

export function writeQuickNoteDraft(storage: TabStorage, note: StoredQuickNote) {
  if (!validNote(note)) throw new Error('Quick Note draft exceeds its limit')
  const next = [...readDrafts(storage).filter(saved => !ownedBy(saved, note)), copyDraft(note)]
  const encoded = JSON.stringify(next)
  if (next.length > maxNotes || encoded.length > maxStorageLength) {
    throw new Error('Quick Note draft storage is full')
  }
  storage.setItem(quickNoteDraftKey, encoded)
}

export function removeQuickNoteDraft(storage: TabStorage, note: StoredQuickNote) {
  const drafts = readDrafts(storage)
  const next = drafts.filter(saved => !(ownedBy(saved, note) && saved.generation === note.generation &&
    saved.baseRevision === note.baseRevision && saved.destination === note.destination &&
    saved.body === note.body && saved.uncertain === note.uncertain))
  if (next.length === drafts.length) return
  if (next.length) storage.setItem(quickNoteDraftKey, JSON.stringify(next))
  else storage.removeItem(quickNoteDraftKey)
}

export function reviewQuickNoteDraft(note: StoredQuickNote, owner: ClientContext, revision: number, destinationExists: boolean) {
  if (!ownedBy(note, owner)) return 'unavailable'
  if (note.generation !== owner.generation || note.baseRevision !== revision || (note.destination && !destinationExists)) {
    return 'review'
  }
  return 'ready'
}
