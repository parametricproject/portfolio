// SPDX-License-Identifier: Apache-2.0
import {readClientContext, type ClientContext} from './api'
import {createPersistentDraftStorage} from './persistent-drafts'
import {changedDraftFields, readNativeDraft, removeNativeDraft, reviewNativeDraft, sameDraftContext,
  validNativeContext, writeNativeDraft, type DraftFields, type NativeDraftRecord} from './native-drafts'

export class NativeDraftEditor {
  candidate = $state.raw<NativeDraftRecord>()
  notice = $state('')
  checking = $state(false)
  ready = $state(false)
  private selection?: {kind: string; target: string; revision: number; initial: DraftFields}
  private owner?: ClientContext
  private persisted?: NativeDraftRecord
  uncertain = $state(false)
  private sequence = 0

  async begin(kind: string, target: string, revision: number, initial: DraftFields) {
    this.detach()
    const sequence = this.sequence
    this.selection = {kind, target, revision, initial}
    this.checking = true
    try {
      const owner = await readClientContext()
      if (sequence !== this.sequence) return
      if (!validNativeContext(owner)) throw new Error('Missing draft context')
      const storage=createPersistentDraftStorage(owner,'experiences')
      this.candidate=readNativeDraft(storage,owner,kind,target)
      if(!this.candidate && storage!==window.sessionStorage){
        const legacy=readNativeDraft(window.sessionStorage,owner,kind,target)
        if(legacy){
          writeNativeDraft(storage,legacy)
          removeNativeDraft(window.sessionStorage,legacy)
          this.candidate=legacy
        }
      }
      this.owner = owner
      this.ready = true
    } catch {
      if (sequence === this.sequence) this.notice = 'Draft storage is unavailable. Keep this editor open to retain your input.'
    } finally {
      if (sequence === this.sequence) this.checking = false
    }
  }

  detach() {
    this.sequence++
    this.checking = false
    this.ready = false
    this.candidate = undefined
    this.owner = undefined
    this.selection = undefined
    this.persisted = undefined
    this.uncertain = false
    this.notice = ''
  }

  capture(input: DraftFields) {
    if (!this.owner || !this.selection || this.candidate) return
    const {kind, target, revision, initial} = this.selection
    const fields = changedDraftFields(input, initial)
    if (!Object.keys(fields).length) {
      if (this.persisted && !this.uncertain) this.clearWritten(this.persisted)
      return
    }
    const record: NativeDraftRecord = {
      version: 1, contextId: this.owner.contextId, profileId: this.owner.profileId, generation: this.owner.generation,
      kind, target, revision, fields, uncertain: this.uncertain,
    }
    try {
      writeNativeDraft(createPersistentDraftStorage(this.owner,'experiences'), record)
      this.persisted = record
      this.notice = ''
    } catch {
      this.notice = 'Could not store the latest draft in this browser. Keep the editor open or copy your input.'
    }
  }

  submitting(input: DraftFields) {
    this.uncertain = true
    this.capture(input)
    return this.persisted
  }

  clearWritten(record = this.persisted) {
    if (!record) return true
    try {
      removeNativeDraft(createPersistentDraftStorage(this.owner ?? record,'experiences'), record)
      if (this.persisted === record) this.persisted = undefined
      return true
    } catch {
      this.notice = 'Could not clear the retained draft in this browser.'
      return false
    }
  }

  async canPreview(record: NativeDraftRecord) {
    if (this.candidate !== record || this.checking) return false
    const sequence = this.sequence
    this.checking = true
    try {
      const owner = await readClientContext()
      if (sequence !== this.sequence) return false
      if (!validNativeContext(owner) || !sameDraftContext(owner, record)) throw new Error('Foreign draft context')
      return this.candidate === record
    } catch {
      if (sequence === this.sequence) this.notice = 'Could not confirm this draft belongs to the active browser context.'
      return false
    } finally {
      if (sequence === this.sequence) this.checking = false
    }
  }

  async recover(record: NativeDraftRecord, revision: number, targetAvailable: boolean, acceptedReview: boolean, apply: (fields: DraftFields) => void) {
    const selection = this.selection
    if (!selection || this.candidate !== record || this.checking) return
    const sequence = this.sequence
    this.checking = true
    try {
      const owner = await readClientContext()
      if (sequence !== this.sequence) return
      if (!validNativeContext(owner)) throw new Error('Missing draft context')
      const review = reviewNativeDraft(record, owner, revision, targetAvailable)
      if (review === 'unavailable') {
        this.notice = 'This draft no longer belongs to the active editor. Review retained drafts in Settings.'
        return
      }
      if (review === 'review' && !acceptedReview) {
        this.notice = 'The target or profile generation changed. Review the retained input before applying it.'
        return
      }
      this.owner = owner
      this.selection = {...selection, revision}
      this.uncertain = record.uncertain
      this.persisted = record
      this.candidate = undefined
      apply(record.fields)
      this.notice = record.uncertain ? 'Check the saved content before retrying. An earlier submission may have succeeded.' : ''
    } catch {
      if (sequence === this.sequence) this.notice = 'Could not confirm the current browser context. The retained draft is still available.'
    } finally {
      if (sequence === this.sequence) this.checking = false
    }
  }

  async discardCandidate() {
    const candidate = this.candidate
    if (!candidate || this.checking) return
    const sequence = this.sequence
    this.checking = true
    try {
      const owner = await readClientContext()
      if (sequence !== this.sequence) return
      if (!validNativeContext(owner) || !sameDraftContext(candidate, owner)) throw new Error('Foreign draft context')
      if (this.clearWritten(candidate)) this.candidate = undefined
    } catch {
      if (sequence === this.sequence) this.notice = 'Could not verify the active context to discard this draft.'
    } finally {
      if (sequence === this.sequence) this.checking = false
    }
  }
}
