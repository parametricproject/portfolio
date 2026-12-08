import type {ChartContent, SheetInfo} from './calculation-contract'
// Version 1. Wire fields use logical coordinates and native identities.
export interface FocusScope {
  projectId: string
  workspaceId: string
  environmentRevision: number
  workspaceRevision: number
}

export interface LogicalRect {
  x: number
  y: number
  width: number
  height: number
}

export interface FocusRecord {
  id: string
  workspaceId: string
  name: string
  rect: LogicalRect
  revision: number
  elementCount: number
  createdAt: string
  modifiedAt: string
}

export interface ElementRecord {
  id: string
  focusId: string
  type: string
  rect: LogicalRect
  order: number
  contentRevision: number
  rotation?: number // clockwise degrees about rectangle center
  groupId?: string
  locked?: boolean
}

export interface TextElement extends ElementRecord {
  type:'wb08.text'
  body:string
  spans?:TextSpan[]
}

export interface FocusComposition {
  workspaceId: string
  compositionRevision: number
  entries: FocusRecord[] // back to front
}

export interface FocusDetail {
  compositionRevision: number
  focus: FocusRecord
  elements: NativeElement[]
}

export interface FocusGenesis {
  chart?:ChartContent
  initialRect?:LogicalRect
  draw?:DrawContent
  image?:ImageContent
  initialType?:NativeKind|'empty'
  rowCount?:number
  columnCount?:number
  requestId: string
  compositionRevision: number
  name?: string
  x: number
  y: number
  body: string
}

export interface GenesisReceipt {
  firstInProject?: boolean
  requestId: string
  focusId: string
  elementId: string
}

export type FocusChange =
  | {action: 'rename'; focusId: string; revision: number; name: string}
  | {action: 'rectangle'; focusId: string; revision: number; rect: LogicalRect}
  | {action: 'layer'; focusId: string; compositionRevision: number; step: -1 | 1}
  | {action: 'delete'; focusId: string; revision: number; confirmation: string; elementCount: number; compositionRevision: number}

export interface TextChange {
  focusId: string
  elementId: string
  contentRevision: number
  body: string
  spans?: TextSpan[]
}

export interface FocusAPIv1 {
  visual(scope:FocusScope,command:VisualChange):Promise<FocusDetail>
  composition(scope: FocusScope): Promise<FocusComposition>
  detail(scope: FocusScope, focusId: string): Promise<FocusDetail>
  genesis(scope: FocusScope, command: FocusGenesis): Promise<GenesisReceipt>
  receipt(scope: FocusScope, requestId: string): Promise<GenesisReceipt>
  change(scope: FocusScope, command: FocusChange): Promise<FocusComposition>
  text(scope: FocusScope, command: TextChange): Promise<FocusDetail>
}

export interface TextSpan {
  start:number; end:number // UTF-16 half-open offsets; sorted, disjoint
  bold?:boolean; italic?:boolean; underline?:boolean; heading?:1|2|3
  list?:'bullet'|'number'; size?:number; color?:string; align?:'left'|'center'|'right'
  reference?:string // stable source UUID; covers one U+FFFC in body
}
export type ElementOperation =
  | {action:'create'; type:NativeKind; x:number; y:number; rowCount?:number; columnCount?:number; chart?:ChartContent}
  | {action:'create'; type:'wb08.text'; rect:LogicalRect}
  | {action:'create';type:'wb04.draw';rect:LogicalRect;draw:DrawContent}
  | {action:'create';type:'wb06.image';rect:LogicalRect;image:ImageContent}
  | {action:'move'; ids:string[]; dx:number; dy:number}
  | {action:'resize'; ids:string[]; rect:LogicalRect}
  | {action:'rotate'; ids:string[]; degrees:number}
  | {action:'layer'; ids:string[]; step:1|-1}
  | {action:'align'; ids:string[]; edge:'left'|'center'|'right'|'top'|'middle'|'bottom'}
  | {action:'delete'; ids:string[]; confirmedCount:number}
  | {action:'group'|'ungroup'|'lock'|'unlock'|'duplicate'; ids:string[]}
export type ElementCommand = {focusId:string; revision:number} & ElementOperation
export type AttributeType='text'|'integer'|'decimal'|'boolean'|'date'
export interface NativeSource {id:string;kind:'entity'|'attribute'|'file'|'domain'|'schema'|'folder'; name:string;revision:number;domain?:string;parentId?:string;value?:string;alias?:string;valueType?:AttributeType;schemaId?:string;size?:number;sha256?:string}
export interface SourceResolution {id:string;status:'available'|'missing'|'unavailable';source?:NativeSource}
export type SourceCommand =
 | {action:'domain';name:string}
 | {action:'schema';parentId:string;name:string;valueType:AttributeType}
 | {action:'entity';domain:string;name:string;alias?:string}
 | {action:'attribute';parentId:string;name:string;value:string;valueType?:AttributeType;schemaId?:string}
 | {action:'folder';name:string;parentId?:string}
 | {action:'move';id:string;revision:number;parentId:string}
 | {action:'import';name:string;data:string;parentId?:string}
 | {action:'update';id:string;revision:number;name:string;value?:string;alias?:string}
 | {action:'delete';id:string;revision:number;confirm:true}

export type NativeKind='wb05.spreadsheet'|'wb02.chart'|'wb04.draw'|'wb06.image'|'wb01.kanban'|'wb03.table'|'wb08.text'|'wb07.milestone'|'wb09.list'
export interface ListItem {id:string;title:string;completed:boolean;date:string;time:string;recurrence:''|'daily'|'weekly'|'monthly'|'yearly';references:string[]}
export interface WorkContent {title:string;completed:boolean;date:string;notify:boolean;references:string[];items:ListItem[]}
export interface WorkElement extends ElementRecord {type:'wb07.milestone'|'wb09.list';work:WorkContent}
export type NativeElement=ComputationalElement|TextElement|WorkElement|StructuredElement|DrawElement|ImageElement
export interface WorkTarget {projectId:string;workspaceId:string;focusId:string;elementId:string;itemId?:string}
export interface MilestoneProjection extends WorkTarget {title:string;projectName:string;completed:boolean;date:string}
export interface NativeAlert {occurrence?:string;acknowledged?:boolean;id:string;source:'profile'|'milestone'|'list';title:string;projectName?:string;target?:WorkTarget}
export interface NotificationPolicy {projectEnabled:boolean;focusOverride:boolean|null;revision:number}

export interface Card {id:string;title:string;body:string;references:string[]}
export type ColumnType='text'|'integer'|'decimal'|'boolean'|'date'|'entity'|'file'|'projection'
export interface TableColumn {id:string;name:string;type:ColumnType;entityColumnId?:string;attributeId?:string}
export interface TableRow {id:string;name?:string;cells:Record<string,string>}
export interface StructuredContent {title:string;cards?:Card[];columns?:TableColumn[];rows?:TableRow[];sort?:{columnId:string;descending:boolean};filter?:{columnId:string;text:string}}
export interface StructuredElement extends ElementRecord {type:'wb01.kanban'|'wb03.table';structured:StructuredContent}

export interface DrawAnchor {targetId:string;x:number;y:number}
export interface DrawContent {kind:'freehand'|'line'|'arrow'|'rectangle'|'ellipse';points:{x:number;y:number}[];stroke:string;width:number;dashed:boolean;fill:string;opacity:number;start?:DrawAnchor;end?:DrawAnchor}
export interface ImageContent {sourceId:string;crop:LogicalRect;fit:'contain'|'cover';opacity:number;aspect:boolean}
export interface DrawElement extends ElementRecord {type:'wb04.draw';draw:DrawContent}
export interface ImageElement extends ElementRecord {type:'wb06.image';image:ImageContent}
export type VisualChange={focusId:string;elementId:string;contentRevision:number}&({draw:DrawContent}|{image:ImageContent})

export type ComputationalElement = (ElementRecord & {type:"wb05.spreadsheet"; sheet:SheetInfo}) | (ElementRecord & {type:"wb02.chart"; chart:ChartContent})
