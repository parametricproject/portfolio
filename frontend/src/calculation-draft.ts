import {RequestError} from './api.ts'
import type {ChartContent,SheetInfo,SheetPatch} from './calculation-contract'
import type {ComputationalElement} from './focus-contract'

export const calculationLimitMessage='Calculation limit reached. Narrow the range, apply fewer changes at once, or reduce formula dependencies.'
export function calculationLimit(error:unknown){
  return error instanceof RequestError && error.status===422 && error.message==='calculation_budget'
}
export function newChart():ChartContent{
  return {type:'bar',title:'',xLabel:'',yLabel:'',legend:true,series:[]}
}
export function copyChart(chart:ChartContent):ChartContent{
  const copy=JSON.parse(JSON.stringify(chart))
  const result:ChartContent={...newChart(),...copy,series:copy.series ?? []}
  if(result.type!=='scatter')for(const s of result.series)delete s.xEntities
  return result
}
export function chartIssue(chart:ChartContent,first=false){
  const series=chart.series ?? []
  const bytes=new TextEncoder()
  const tooLong=(s:string|undefined)=>bytes.encode(s ?? '').length>320
  if([chart.title,chart.xLabel,chart.yLabel].some(tooLong))return 'Keep the title and axis labels within 320 UTF-8 bytes each.'
  if(series.length>16 || series.reduce((n,s)=>n+(s.points?.length ?? s.entities?.length ?? 0),0)>4096)return 'Choose at most 16 series and 4,096 points.'
  if(chart.type==='pie' && series.length>1)return 'Pie uses one series.'
  let data=false
  for(const s of series){
    if(tooLong(s.label) || s.points?.some(p=>tooLong(p.label)))return 'Keep series and point labels within 320 UTF-8 bytes each.'
    if(chart.type==='scatter' && s.xEntities?.length && s.xEntities.length!==s.entities?.length)return 'Pair each Y attribute with a numeric X attribute.'
    if(s.source || s.entities?.length){data=true;continue}
    let positive=false
    for(const point of s.points ?? []){
      if(!Number.isFinite(point.y) || chart.type==='scatter' && !Number.isFinite(point.x))return 'Enter finite values for every point.'
      if(chart.type==='pie' && point.y!<0)return 'Pie values must be nonnegative.'
      if(point.y!>0)positive=true
      data=true
    }
    if(chart.type==='pie' && s.points?.length && !positive)return 'Pie needs a positive total.'
  }
  return first && !data ? 'Add chart data or choose a numeric source.' : ''
}
interface DraftBase {focusId:string;elementId:string;revision:number;missing:boolean;conflict?:{row:ComputationalElement;revision:number}}
export interface SourceChoice {
  kind?:'sheet'|'table'|'entity';elementId?:string;columnId?:string;category?:string
  rowId?:string;endRowId?:string;entityId?:string;attributeId?:string;xEntityId?:string;xAttributeId?:string
}
export interface ChartControls {series:number;source:SourceChoice}
export interface SheetControls {source?:SourceChoice;rowId?:string;columnId?:string;alias?:string;size?:string;moveTo?:string}
export interface SpreadsheetDraft extends DraftBase {type:'wb05.spreadsheet';sheet:SheetInfo;patch:SheetPatch; controls?:SheetControls}
export interface ChartDraft extends DraftBase {type:'wb02.chart';chart:ChartContent;saved:ChartContent;controls?:ChartControls}
export function calculationDraft(focusId:string,row:ComputationalElement):SpreadsheetDraft|ChartDraft{
  const common={focusId,elementId:row.id,revision:row.contentRevision,missing:false}
  return row.type==='wb05.spreadsheet'?{...common,type:row.type,sheet:row.sheet,patch:{cells:[],axes:[]}}:
    {...common,type:row.type,chart:copyChart(row.chart),saved:copyChart(row.chart)}
}
