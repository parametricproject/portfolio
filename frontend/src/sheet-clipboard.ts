import {browserUUID} from './browser-uuid.ts'
import type {NativeElement} from './focus-contract'
import type {SheetInfo,SheetPatch} from './calculation-contract'
import {batchLimit,cellKey} from './sheet-grid.ts'

export const sheetClipboardType='application/x-portfolio-cells'

// Some browsers expose only text/plain during a native clipboard event.
export function readSheetToken(data:DataTransfer){
  try{return data.getData(sheetClipboardType)}catch{return ''}
}

export function writeSheetToken(data:DataTransfer,token:string){
  try{
    data.setData(sheetClipboardType,token)
    return Array.from(data.types).includes(sheetClipboardType)
  }catch{return false}
}

interface CopiedRange {
  token:string;profileId:string;focusId:string;elementId:string;revision:number
  rows:string[];columns:string[]
}

// The Project mount owns this slot. The system clipboard carries only its
// random token alongside the consumer's ordinary text/plain representation.
export class SheetClipboard {
  private range?:CopiedRange

  remember(profileId:string,source:NativeElement,rows:string[],columns:string[]){
    const token=browserUUID()
    this.range={token,profileId,focusId:source.focusId,elementId:source.id,revision:source.contentRevision,
      rows:[...rows],columns:[...columns]}
    return token
  }

  paste(token:string,profileId:string,target:NativeElement,elements:NativeElement[],layout:SheetInfo,row:number,column:number,patch:SheetPatch):SheetPatch|undefined{
    const range=this.range
    if(!range || range.token!==token || range.profileId!==profileId || range.focusId!==target.focusId)return
    const sameSheet=range.elementId===target.id
    const source=sameSheet?target:elements.find(e=>e.id===range.elementId && e.focusId===target.focusId)
    if(source?.type!=='wb05.spreadsheet' || source.contentRevision!==range.revision)
      throw Error('The copied Spreadsheet changed or was removed. Copy the source cells again.')
    if(patch.axes.length)throw Error('Apply structural changes before pasting copied cells.')
    const rows=layout.rows.slice(row,row+range.rows.length),columns=layout.columns.slice(column,column+range.columns.length)
    if(rows.length!==range.rows.length || columns.length!==range.columns.length)throw Error('Paste exceeds the grid. Add rows or columns first.')
    const sourceFields=sameSheet?{}:{sourceElementId:source.id,sourceRevision:range.revision}
    const copied=rows.flatMap((r,i)=>columns.map((c,j)=>({...sourceFields,sourceRow:range.rows[i],sourceColumn:range.columns[j],rowId:r.id,columnId:c.id})))
    const destinations=new Set(copied.map(p=>cellKey(p.rowId,p.columnId)))
    const keep=(p:{rowId:string;columnId:string})=>!destinations.has(cellKey(p.rowId,p.columnId))
    const copies=[...(patch.copies ?? []).filter(keep),...copied],cells=patch.cells.filter(keep)
    if(copies.length+cells.length>batchLimit)throw Error('Apply before copying more cells.')
    return {...patch,copies,cells}
  }
}
