import type {ElementRecord,FocusDetail,TextChange,TextElement,TextSpan} from './focus-contract'

import {visualBounds} from './visual-geometry.ts'

type SavedText={body:string;revision:number;spans:TextSpan[]}
export interface TextDraft {
  type:'wb08.text'
  focusId:string
  elementId:string
  body:string
  saved:string
  revision:number
  missing:boolean
  spans:TextSpan[]
  savedSpans:TextSpan[]
  conflict?:SavedText
}

export function textDraft(focusId:string, element:TextElement):TextDraft {
  return {type:'wb08.text',focusId,spans:element.spans ?? [],savedSpans:element.spans ?? [],elementId:element.id,body:element.body,saved:element.body,revision:element.contentRevision,missing:false}
}

function sameSpans(a:TextSpan[],b:TextSpan[]){
  return a.length===b.length && a.every((s,i)=>Object.keys(s).length===Object.keys(b[i]).length &&
    (Object.keys(s) as (keyof TextSpan)[]).every(k=>s[k]===b[i][k]))
}
export function textDirty(draft:TextDraft){
  return draft.body!==draft.saved || !sameSpans(draft.spans,draft.savedSpans)
}
export function reconcileText(draft:TextDraft, detail:FocusDetail|undefined):TextDraft {
  const element=detail?.focus.id===draft.focusId ? detail.elements.find(row=>row.id===draft.elementId && row.focusId===draft.focusId) : undefined
  if(!element || element.type!=='wb08.text')return draft.missing ? draft : {...draft,missing:true}
  if(element.contentRevision<(draft.conflict?.revision ?? draft.revision))return draft
  if(draft.conflict?.revision===element.contentRevision || element.contentRevision===draft.revision)
    return draft.missing ? {...draft,missing:false} : draft
  if(!textDirty(draft) || (draft.body===element.body && sameSpans(draft.spans,element.spans ?? [])))return textDraft(draft.focusId,element)
  return {...draft,missing:false,conflict:{spans:element.spans ?? [],body:element.body,revision:element.contentRevision}}
}

export function reviewText(draft:TextDraft, retain:boolean):TextDraft {
  const latest=draft.conflict
  if(!latest)return draft
  return {...draft,body:retain ? draft.body : latest.body,saved:latest.body,spans:retain ? draft.spans : latest.spans,savedSpans:latest.spans,revision:latest.revision,conflict:undefined}
}

export function textCommand(draft:TextDraft):TextChange|undefined {
  if(draft.missing || draft.conflict || !textDirty(draft) ||
    /[\uD800-\uDFFF]/u.test(draft.body) || new TextEncoder().encode(draft.body).length>16384)return
  return {focusId:draft.focusId,elementId:draft.elementId,contentRevision:draft.revision,body:draft.body,...(draft.spans.length || draft.savedSpans.length ? {spans:draft.spans} : {})}
}

export function editorBounds(elements:ElementRecord[]) {
  let left=0,top=0,right=0,bottom=0
  for(const element of elements){
    const rect=visualBounds(element,elements)
    left=Math.min(left,rect.x);top=Math.min(top,rect.y)
    right=Math.max(right,rect.x+rect.width);bottom=Math.max(bottom,rect.y+rect.height)
  }
  return {left:left-24,top:top-24,width:right-left+48,height:bottom-top+48}
}

interface EditorSaveContext {
  live:boolean
  overlay:boolean
  prompting:boolean
  finish:boolean
  answer:(allow:boolean)=>void
  close:()=>void
  focusBody:()=>void
}

export async function finishEditorSave(pending:Promise<boolean>,current:()=>EditorSaveContext){
  const saved=await pending
  const view=current()
  if(!view.live)return
  if(view.prompting)view.answer(saved && !view.overlay)
  if(view.overlay)return
  if(!saved)view.focusBody()
  else if(!view.prompting && view.finish)view.close()
}

type TextField=HTMLInputElement|HTMLTextAreaElement

export function captureCaret(field:TextField|null|undefined){
  if(!field || field.selectionStart===null || field.selectionEnd===null)return
  return {field,role:field.dataset.role,start:field.selectionStart,end:field.selectionEnd,direction:field.selectionDirection ?? 'none'}
}

export function restoreCaret(range:ReturnType<typeof captureCaret>,field:TextField){
  if(range && (range.role ? range.role===field.dataset.role : range.field===field))
    field.setSelectionRange(range.start,range.end,range.direction)
}

// Fieldsets may still be disabled until the Overlay ownership change renders.
// Resolve identity and availability after that render, including a pending Apply.
export async function restoreProjectFocus(updated:Promise<void>,current:()=>boolean,
  candidates:()=>Array<HTMLElement|undefined|null|false|''>,range:ReturnType<typeof captureCaret>){
  await updated
  if(!current())return
  const control=candidates().find((node):node is HTMLElement=>!!node && node.isConnected &&
    !!node.getClientRects().length && !node.closest('[inert],[hidden]') && !node.matches(':disabled'))
  if(!control)return
  control.focus({preventScroll:true})
  if(control instanceof HTMLInputElement || control instanceof HTMLTextAreaElement)restoreCaret(range,control)
}
