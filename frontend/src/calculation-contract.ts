// Focus-local references use stable native IDs. Aliases are local to one formula.
export interface SourceBinding {
  kind: 'sheet'|'table'|'entity'
  elementId?:string; rowId?:string; columnId?:string; endRowId?:string; endColumnId?:string
  entityId?:string; attributeId?:string
}
export interface CellFormat {bold?:boolean; italic?:boolean; align?:'left'|'right'|'center'; number?:'general'|'fixed2'|'percent'}
export interface CellInput {rowId:string; columnId:string; input:string; format?:CellFormat; sources?:Record<string,SourceBinding>}
export interface Scalar {kind:'blank'|'number'|'text'|'boolean'|'error'; number?:number; text?:string; boolean?:boolean}
export interface SheetAxis {id:string;size:number}
export interface SheetInfo {rows:SheetAxis[]; columns:SheetAxis[]}
export interface SheetPage {projectionRevision?:number;revision:number; cells:(CellInput & {value:Scalar})[]}
export interface SheetAxisEdit {axis:'row'|'column'; action:'insert'|'delete'|'move'|'resize'; id:string; index?:number; size?:number}
export interface SheetPatch {cells:CellInput[]; axes:SheetAxisEdit[]; copies?:{sourceElementId?:string;sourceRevision?:number;sourceRow:string; sourceColumn:string; rowId:string;columnId:string}[]}
export interface ChartSeries {label:string;color:string;points?:{label:string;x?:number;y?:number}[]; source?:SourceBinding; categoryColumnId?:string; entities?:SourceBinding[]; xEntities?:SourceBinding[]}
export interface ChartContent {type:'bar'|'line'|'pie'|'scatter';title:string;xLabel:string;yLabel:string;legend:boolean;series:ChartSeries[]}
export interface ChartProjection {projectionRevision?:number;revision:number;series:{label:string;source?:SourceBinding;sourceRevision?:number;error?:string;points:{label:string;x?:number;y?:number;status:string}[]}[];error?:string}
