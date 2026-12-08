// SPDX-License-Identifier: Apache-2.0
import type {ClientContext} from './api'

export type DraftFields = Record<string, string | string[]>
export interface NativeDraftRecord extends ClientContext {
  version: 1
  kind: string
  target: string
  revision: number
  fields: DraftFields
  uncertain: boolean
}

type TabStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>
const key = 'portfolio.native-drafts.v1'
const maxRecords = 24
const maxLength = 128 * 1024

function bounded(value: unknown, length = 200): value is string {
  return typeof value === 'string' && value.length > 0 && value.length <= length
}

export function validNativeContext(owner: ClientContext): boolean {
  return !!owner && bounded(owner.contextId, 256) && bounded(owner.profileId) && bounded(owner.generation, 256)
}

function validFields(value: unknown): value is DraftFields {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false
  const fields = Object.entries(value)
  return fields.length <= 16 && fields.every(([name, input]) =>
    /^[a-z][a-zA-Z0-9]{0,31}$/.test(name) && name !== 'constructor' && name !== 'prototype' &&
    (typeof input === 'string' && input.length <= 8192 ||
     Array.isArray(input) && input.length <= 32 && input.every(item => typeof item === 'string' && item.length <= 256)))
}

function read(storage: TabStorage): NativeDraftRecord[] {
  const data = storage.getItem(key)
  if (data === null) return []
  if (data.length > maxLength) throw new Error('Native draft storage exceeds its limit')
  const rows = JSON.parse(data) as NativeDraftRecord[]
  if (!Array.isArray(rows) || rows.length > maxRecords || rows.some(row =>
    !validNativeContext(row) || row.version !== 1 || !bounded(row.kind, 64) || !bounded(row.target) ||
    !Number.isSafeInteger(row.revision) || row.revision < 0 || typeof row.uncertain !== 'boolean' ||
    !validFields(row.fields))) throw new Error('Unreadable native draft storage')
  return rows.map(({version, contextId, profileId, generation, kind, target, revision, fields, uncertain}) =>
    ({version, contextId, profileId, generation, kind, target, revision, fields, uncertain}))
}

export function sameDraftContext(a: ClientContext, b: ClientContext) {
  return a.contextId === b.contextId && a.profileId === b.profileId
}

export function listNativeDrafts(storage: TabStorage, owner: ClientContext) {
  return read(storage).filter(row => sameDraftContext(row, owner))
}

export function readNativeDraft(storage: TabStorage, owner: ClientContext, kind: string, target: string) {
  return listNativeDrafts(storage, owner).find(row => row.kind === kind && row.target === target)
}

export function writeNativeDraft(storage: TabStorage, record: NativeDraftRecord) {
  const {contextId, profileId, generation, kind, target, revision, fields, uncertain} = record
  if (!validNativeContext(record) || !bounded(kind, 64) || !bounded(target) || !validFields(fields) ||
      !Number.isSafeInteger(revision) || revision < 0) throw new Error('Invalid native draft')
  const rows = read(storage).filter(row => !(sameDraftContext(row, record) && row.kind === kind && row.target === target))
  rows.push({version: 1, contextId, profileId, generation, kind, target, revision, fields, uncertain})
  const data = JSON.stringify(rows)
  if (rows.length > maxRecords || data.length > maxLength) throw new Error('Native draft storage is full')
  storage.setItem(key, data)
}

export function removeNativeDraft(storage: TabStorage, record: NativeDraftRecord) {
  const rows = read(storage)
  const next = rows.filter(row => !(sameDraftContext(row, record) && row.generation === record.generation &&
    row.kind === record.kind && row.target === record.target && row.revision === record.revision &&
    row.uncertain === record.uncertain && Object.keys(row.fields).length === Object.keys(record.fields).length &&
    Object.entries(row.fields).every(([key, value]) => JSON.stringify(value) === JSON.stringify(record.fields[key]))))
  if (next.length === rows.length) return
  if (next.length) storage.setItem(key, JSON.stringify(next))
  else storage.removeItem(key)
}

export function changedDraftFields(current: DraftFields, initial: DraftFields): DraftFields {
  return Object.fromEntries(Object.entries(current).filter(([key, value]) =>
    Object.hasOwn(initial, key) && JSON.stringify(value) !== JSON.stringify(initial[key])))
}

export function reviewNativeDraft(record: NativeDraftRecord, owner: ClientContext, revision: number, targetAvailable: boolean) {
  if (!targetAvailable || !sameDraftContext(record, owner)) return 'unavailable'
  return record.generation !== owner.generation || record.revision !== revision ? 'review' : 'ready'
}
