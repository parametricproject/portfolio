import type {ChartContent} from './calculation-contract'
import {copyChart} from './calculation-draft.ts'
import type {VisualPlacement} from './visual-geometry'
import {copyVisual} from './visual-draft.ts'
import {RequestError} from './api.ts'
import type {FocusAPIv1, FocusGenesis, FocusScope, LogicalRect} from './focus-contract'
import {canvasHeight, fitView, maxOrigin, type Pose} from './viewport.ts'

export function initialFocusPosition(view: Pose, width: number) {
  const center = (origin: number, visible: number, extent: number, maximum: number) =>
    Math.min(maximum, Math.max(0, Math.round(origin + Math.max(0, (visible - extent) / 2))))
  return {
    x: center(view.x, width / view.zoom, 480, maxOrigin),
    y: center(view.y, view.height / view.zoom, 320, canvasHeight - 320)
  }
}

export function revealFocusView(view:Pose, width:number, rect:LogicalRect) {
  const zoom=Math.min(view.zoom,width/rect.width,view.height/rect.height)
  return fitView(rect.x,rect.y,zoom,view.height)
}

export function validGenesis(body: string) {
  return !/[\uD800-\uDFFF]/u.test(body) && new TextEncoder().encode(body).length <= 16384
}

export function createFocusAttempt(requestId:string, compositionRevision:number, body:string, {x,y}:{x:number;y:number},
  initialType:NonNullable<FocusGenesis['initialType']>,rowCount=2,columnCount=2,placement?:VisualPlacement,chart?:ChartContent) {
  return new GenesisAttempt({requestId,compositionRevision,initialType,x,y,body:initialType==='wb08.text'?body:'',
    ...(placement && (initialType==='wb04.draw' && 'draw' in placement || initialType==='wb06.image' && 'image' in placement)
      ? {initialRect:{...placement.rect},...copyVisual(placement)} : {}),
    ...(initialType==='wb02.chart' && chart?{chart:copyChart(chart)}:{}),
    ...(initialType==='wb03.table' || initialType==='wb05.spreadsheet'?{rowCount,columnCount}:{})})
}

// Keep the attempt until its receipt and resulting composition are reconciled.
export class GenesisAttempt {
  private sent = false
  rejected = false
  readonly command: FocusGenesis
  constructor(command: FocusGenesis, previouslySubmitted=false) { this.sent=previouslySubmitted; this.command = Object.freeze({...command}) }

  async submit(api: FocusAPIv1, scope: FocusScope, current = () => true) {
    if (this.sent) {
      try { return await api.receipt(scope, this.command.requestId) }
      catch (error) {
        if (!(error instanceof RequestError && error.status === 404)) throw error
      }
    }
    if (!current()) throw new Error('Workspace changed during Genesis')
    this.sent = true
    this.rejected = false
    try { return await api.genesis(scope, this.command) }
    catch (error) {
      if (error instanceof RequestError && error.status < 500) {
        this.rejected = true
        throw error
      }
      if (!current()) throw error
      // A lost response may follow a successful commit. Only a missing receipt
      // permits another submission, using this exact frozen request on retry.
      try { return await api.receipt(scope, this.command.requestId) }
      catch (lookup) {
        if (lookup instanceof RequestError && lookup.status === 404) throw error
        throw lookup
      }
    }
  }
}
