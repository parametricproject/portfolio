import type {FocusRecord, LogicalRect} from './focus-contract'
import {canvasHeight, maxOrigin} from './viewport.ts'

export const resizeHandles = ['n','ne','e','se','s','sw','w','nw'] as const
export type FocusHandle = 'move' | typeof resizeHandles[number]
export type Boundary = 'left' | 'right' | 'top' | 'bottom'

export function focusLabel(focus: Pick<FocusRecord,'name'|'id'>) {
  return focus.name || 'Unnamed Focus · ' + focus.id
}
// Show the shortest distinguishing suffix when the full ID would be clipped.
export function focusCaption(focus: FocusRecord, siblings: FocusRecord[]) {
  if(focus.name)return focus.name
  let length=6
  while(length<focus.id.length && siblings.some(other=>!other.name && other.id!==focus.id &&
    other.id.endsWith(focus.id.slice(-length))))length++
  return 'Unnamed · '+focus.id.slice(-length)
}
export function deletionText(focus: Pick<FocusRecord,'name'|'id'>) {
  return focus.name || focus.id
}

function projectAxis(start: number, size: number, delta: number, near: boolean, far: boolean,
    minSize: number, maxStart: number, maxEnd: number) {
  const end = start + size
  let low = 0, high = 0
  if (near && far) {
    // Translate the whole interval.
    low = -start
    high = Math.min(maxStart - start, maxEnd - end)
  } else if (near) {
    low = -start
    high = Math.min(maxStart - start, size - minSize)
  } else if (far) {
    low = minSize - size
    high = maxEnd - end
  } else return {start, size, blocked:0}
  const step = Math.min(high, Math.max(low, Math.round(delta)))
  const blocked = delta < low ? -1 : delta > high ? 1 : 0
  return {start:start + (near ? step : 0), size:size + (near === far ? 0 : near ? -step : step), blocked}
}

export function projectRectangle(rect: LogicalRect, handle: FocusHandle, dx: number, dy: number) {
  const move = handle === 'move'
  const x = projectAxis(rect.x, rect.width, dx, move || handle.includes('w'), move || handle.includes('e'),
    160, maxOrigin, Number.MAX_SAFE_INTEGER)
  const y = projectAxis(rect.y, rect.height, dy, move || handle.includes('n'), move || handle.includes('s'),
    96, canvasHeight, canvasHeight)
  const edges: Boundary[] = []
  if (x.blocked) edges.push(x.blocked < 0 ? 'left' : 'right')
  if (y.blocked) edges.push(y.blocked < 0 ? 'top' : 'bottom')
  return {rect:{x:x.start,y:y.start,width:x.size,height:y.size},edges}
}

export function reboundRectangle(rect: LogicalRect, handle: FocusHandle, edges: Boundary[], distance: number) {
  const dx = edges.includes('left') ? distance : edges.includes('right') ? -distance : 0
  const dy = edges.includes('top') ? distance : edges.includes('bottom') ? -distance : 0
  return projectRectangle(rect,handle,dx,dy).rect
}

// Pointer deltas use CSS pixels. Native scroll rebasing does not alter them.
// Drop pressure only on blocked axes so reversing direction responds at once.
export class FocusGesture {
  readonly focus: FocusRecord
  readonly pointer: number
  readonly handle: FocusHandle
  private anchorX: number
  private anchorY: number
  private base: LogicalRect
  private ended = false
  private actionPress: boolean
  private scale: number
  rect: LogicalRect
  edges: Boundary[] = []

  constructor(focus: FocusRecord, handle: FocusHandle, pointer: number, x: number, y: number, scale: number, actionPress=false) {
    this.actionPress = actionPress
    this.focus = focus
    this.handle = handle
    this.pointer = pointer
    this.anchorX = x
    this.anchorY = y
    this.scale = scale
    this.base = {...focus.rect}
    this.rect = {...focus.rect}
  }
  update(x: number, y: number) {
    if(this.ended)return
    if(this.actionPress){
      if(Math.hypot(x-this.anchorX,y-this.anchorY)<5)return
      this.actionPress=false
    }
    const result = projectRectangle(this.base,this.handle,(x-this.anchorX)/this.scale,(y-this.anchorY)/this.scale)
    this.rect = result.rect
    this.edges = result.edges
    if (result.edges.includes('left') || result.edges.includes('right')) {
      this.base.x = this.rect.x
      this.base.width = this.rect.width
      this.anchorX = x
    }
    if (result.edges.includes('top') || result.edges.includes('bottom')) {
      this.base.y = this.rect.y
      this.base.height = this.rect.height
      this.anchorY = y
    }
  }
  get awaitingClick(){return this.actionPress && !this.ended}
  cancel() { this.ended=true }
  finish(pointer: number, x: number, y: number) {
    if(this.ended || pointer!==this.pointer)return
    this.update(x,y)
    this.ended=true
    if(this.actionPress)return {focus:this.focus,openActions:true as const}
    if(this.changed)return {focus:this.focus,rect:this.rect}
  }
  get changed() {
    const r=this.rect, old=this.focus.rect
    return r.x!==old.x || r.y!==old.y || r.width!==old.width || r.height!==old.height
  }
}

// Keyboard and assistive activation can generate a click without a pointer
// sequence. Only consume the matching click from a handled pointer press.
export function handledPointerClick(pointer:number|undefined,event:MouseEvent & {pointerType?:string;pointerId?:number},releasedPointer?:number){
  return pointer!==undefined && (event.pointerType ? event.pointerId===pointer : event.detail>0 && releasedPointer===pointer)
}

export function adjacentPlacements(record:FocusRecord, records:FocusRecord[]) {
  const {x,y,width,height}=record.rect
  const candidates=[
    {side:'right',x:x+width+24,y},
    {side:'below',x,y:y+height+24}
  ]
  return candidates.filter(p=>p.x<=maxOrigin && p.y+320<=canvasHeight && !records.some(({rect:r})=>
    p.x<r.x+r.width && p.x+480>r.x && p.y<r.y+r.height && p.y+320>r.y))
}
