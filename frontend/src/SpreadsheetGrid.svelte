<script lang="ts">
  import {browserUUID} from './browser-uuid.ts'
  import {tick,untrack} from 'svelte'
  import {sheetPage,RequestError} from './api'
  import {readSheetToken,writeSheetToken} from './sheet-clipboard'
  import {calculationReads} from './calculation-context'
  import {calculationLimit,calculationLimitMessage,type SpreadsheetDraft} from './calculation-draft'
  import type {CellInput,CellFormat,SheetPage,SheetAxisEdit,SourceBinding} from './calculation-contract'
  import type {ComputationalElement,NativeElement} from './focus-contract'
  import {batchLimit,pageRows,pageColumns,columnName,cellKey,scalarText,sheetLayout,readWindow,pasteRows,cellTSV,pasteExternal,updateCells} from './sheet-grid'
  import EntityBindingLabel from './EntityBindingLabel.svelte'
  import CalculationSource from './CalculationSource.svelte'
  type Sheet=Extract<ComputationalElement,{type:'wb05.spreadsheet'}>
  let {element,draft=$bindable(),disabled=false,elements=[],initialSelection,readingRow=0,readingColumn=0,pasting=$bindable(false)}:{element:Sheet;draft?:SpreadsheetDraft;disabled?:boolean;readingRow?:number;readingColumn?:number;pasting?:boolean;elements?:NativeElement[];initialSelection?:(b:SourceBinding,category:string|undefined)=>void}=$props()
  const reads=calculationReads()
  let info=$derived(sheetLayout(element.sheet,draft?.patch.axes ?? []))
  let activeRow=$state(untrack(()=>element.sheet.rows[0]?.id ?? '')),activeColumn=$state(untrack(()=>element.sheet.columns[0]?.id ?? ''))
  let anchorRow=$state(untrack(()=>activeRow)),anchorColumn=$state(untrack(()=>activeColumn))
  let r=$derived(Math.max(0,info.rows.findIndex(a=>a.id===activeRow))),c=$derived(Math.max(0,info.columns.findIndex(a=>a.id===activeColumn)))
  let top=$derived(Math.floor((draft?r:readingRow)/pageRows)*pageRows),left=$derived(Math.floor((draft?c:readingColumn)/pageColumns)*pageColumns)
  let visible=$derived({rows:info.rows.slice(top,top+pageRows),columns:info.columns.slice(left,left+pageColumns)})
  let cells=$state.raw(new Map<string,SheetPage['cells'][number]>()),ready=$state(false),readMessage=$state(''),notice=$state(''),retry=$state(0)
  let limitedPage=$derived([...cells.values()].some(c=>c.value.kind==='error' && c.value.text==='budget'))
  let input=$state<HTMLInputElement>(),grid=$state<HTMLDivElement>()
  let alias=$derived(draft?.controls?.alias ?? 'SOURCE'),size=$derived(Number(draft?.controls?.size ?? 96))
  let moveTo=$derived(Number(draft?.controls?.moveTo ?? 1)),jump=$state('')
  function rememberInput(change:Partial<NonNullable<SpreadsheetDraft['controls']>>={}){
    if(draft)draft.controls={...draft.controls,rowId:activeRow,columnId:activeColumn,...change}
  }
  $effect(()=>{
    const current=draft
    untrack(()=>{
      if(current?.controls?.rowId && current.controls.columnId){
        activeRow=anchorRow=current.controls.rowId
        activeColumn=anchorColumn=current.controls.columnId
      }
    })
  })
  let rowId=$derived(info.rows[r]?.id ?? ''),colId=$derived(info.columns[c]?.id ?? '')
  let aRow=$derived(Math.max(0,info.rows.findIndex(a=>a.id===anchorRow))),aCol=$derived(Math.max(0,info.columns.findIndex(a=>a.id===anchorColumn)))
  let selection=$derived({r1:Math.min(r,aRow),r2:Math.max(r,aRow),c1:Math.min(c,aCol),c2:Math.max(c,aCol)})
  let cellEdits=$derived(new Map((draft?.patch.cells ?? []).map(p=>[cellKey(p.rowId,p.columnId),p])))
  let copyEdits=$derived(new Map((draft?.patch.copies ?? []).map(p=>[cellKey(p.rowId,p.columnId),p])))
  let canEdit=$derived(!!draft && !disabled && ready && !pasting)
  let windowKey=$derived(JSON.stringify([visible.rows.map(a=>a.id),visible.columns.map(a=>a.id)]))
  $effect(()=>{
    const scope=reads?.scope(),el=element,rev=el.contentRevision
    reads?.generation(el.focusId);windowKey;retry
    let current=true
    const axes=untrack(()=>visible)
    ready=false;readMessage='Loading cells…';cells=new Map()
    if(scope){
      readWindow(el.sheet,axes,rev,(r,c,h,w)=>sheetPage(scope,el.focusId,el.id,r,c,h,w),()=>current)
        .then(result=>{if(current){cells=result;ready=true;readMessage=''}})
        .catch(error=>{if(current){readMessage=calculationLimit(error)?calculationLimitMessage:error instanceof RequestError?'Cell values unavailable.':String(error.message);if(error instanceof RequestError && error.status===401)reads?.expired()}})
    }
    return ()=>{current=false}
  })
  let across=$derived(selection.r1<top || selection.c1<left || selection.r2>=top+pageRows || selection.c2>=left+pageColumns)
  let copyReadError=$state('')
  let copyWindow=$state.raw<Map<string,SheetPage['cells'][number]>>()
  $effect(()=>{
    const el=element,scope=reads?.scope(),area=selection
    reads?.generation(el.focusId)
    copyWindow=undefined;copyReadError=''
    if(!scope || !draft || !across)return
    const axes={rows:info.rows.slice(area.r1,area.r2+1),columns:info.columns.slice(area.c1,area.c2+1)}
    let current=true
    readWindow(el.sheet,axes,el.contentRevision,(r,c,h,w)=>sheetPage(scope,el.focusId,el.id,r,c,h,w),()=>current)
      .then(result=>{if(current)copyWindow=result}).catch(error=>{
        if(current){
          copyReadError=calculationLimit(error)?calculationLimitMessage:'Copy selection unavailable. Refresh cells.'
          notice=copyReadError
        }
      })
    return ()=>{current=false}
  })
  let wantFocus=false
  export function focusField(){wantFocus=true;if(input && !disabled){input.focus({preventScroll:true});wantFocus=false}}
  $effect(()=>{if(ready && !disabled && input && wantFocus)untrack(focusField)})
  function sourceCell(row:string,col:string){
    const key=cellKey(row,col),copy=copyEdits.get(key)
    const saved=cells.get(key) ?? copyWindow?.get(key)
    const sameSheet=copy && (!('sourceElementId' in copy) || copy.sourceElementId===element.id)
    const source=sameSheet?cells.get(cellKey(copy.sourceRow,copy.sourceColumn)):undefined
    return cellEdits.get(key) ?? (copy?source:saved) ?? {rowId:row,columnId:col,input:''}
  }
  function editValue(cell:CellInput,change:Partial<CellInput>){
    if(!draft || !canEdit)return
    if(copyEdits.has(cellKey(rowId,colId))){notice='Apply the copy before editing its translated formula.';return}
    const {input,format,sources}=cell
    try{draft.patch=updateCells(draft.patch,[{rowId,columnId:colId,input,format,sources,...change}]);rememberInput();notice=''}catch(error){notice=(error as Error).message}
  }
  let active=$derived(sourceCell(rowId,colId))
  function select(row:number,col:number,extend=false){
    if(!info.rows[row] || !info.columns[col])return
    if(extend && (Math.abs(row-aRow)+1)*(Math.abs(col-aCol)+1)>batchLimit){notice='Select at most 4,096 cells.';return}
    activeRow=info.rows[row].id;activeColumn=info.columns[col].id
    if(!extend){anchorRow=activeRow;anchorColumn=activeColumn}
  }
  function selectAddress(){
    const match=/^([A-Z]{1,2})([1-9]\d*)$/i.exec(jump.trim())
    if(!match){notice='Enter a cell address such as B12.';return}
    const col=[...match[1].toUpperCase()].reduce((n,k)=>26*n+k.charCodeAt(0)-64,0)-1
    if(!info.columns[col] || !info.rows[+match[2]-1]){notice='Address is outside this Spreadsheet.';return}
    select(+match[2]-1,col);void tick().then(focusField)
  }
  function key(e:KeyboardEvent){
    if(!draft || e.isComposing || e.ctrlKey || e.metaKey || e.altKey || disabled)return
    const deltas:Record<string,number[]>={ArrowUp:[-1,0],ArrowDown:[1,0],ArrowLeft:[0,-1],ArrowRight:[0,1],Enter:[e.shiftKey?-1:1,0]}
    const delta=deltas[e.key]
    if(!delta)return
    if(e.target instanceof HTMLInputElement && !e.shiftKey){
      const field=e.target
      if(e.key==='ArrowLeft' && field.selectionStart!==0 || e.key==='ArrowRight' && field.selectionEnd!==field.value.length)return
    }
    e.preventDefault();e.stopPropagation();select(r+delta[0],c+delta[1],e.shiftKey && e.key!=='Enter');void tick().then(focusField)
  }
  let dragPointer:number|undefined
  export function cancelGesture(){
    const id=dragPointer
    dragPointer=undefined
    if(id!==undefined && grid?.hasPointerCapture(id))grid.releasePointerCapture(id)
    return id!==undefined
  }
  function start(e:PointerEvent,ri:number,ci:number){
    if(!canEdit || e.button!==0 || !e.isPrimary)return
    if(e.target===input && !e.shiftKey)return
    e.preventDefault();select(ri,ci,e.shiftKey);dragPointer=e.pointerId
    grid?.setPointerCapture(e.pointerId)
  }
  function drag(e:PointerEvent){
    if(e.pointerId!==dragPointer || !canEdit)return
    const target=document.elementFromPoint(e.clientX,e.clientY)?.closest<HTMLElement>('[data-sheet-row]')
    if(target && grid?.contains(target))select(Number(target.dataset.sheetRow),Number(target.dataset.sheetColumn),true)
  }
  function end(e:PointerEvent){
    if(e.pointerId!==dragPointer)return
    cancelGesture()
    if(!disabled)void tick().then(focusField)
  }
  $effect(()=>{if(disabled)cancelGesture()})
  function copy(e:ClipboardEvent){
    if(!draft || disabled || !ready || !e.clipboardData)return
    if(e.target instanceof HTMLInputElement && e.target.selectionStart!==e.target.selectionEnd)return
    const {r1,r2,c1,c2}=selection
    e.preventDefault()
    if(across && !copyWindow){notice=copyReadError || 'Wait for the selected cells to load before copying.';return}
    if(draft.patch.axes.length || draft.patch.cells.length || draft.patch.copies?.length){
      notice='Apply pending edits before copying a range with its relative and absolute references.';return
    }
    const rows=info.rows.slice(r1,r2+1).map(a=>a.id),cols=info.columns.slice(c1,c2+1).map(a=>a.id)
    try{
      e.clipboardData.setData('text/plain',rows.map(id=>cols.map(col=>cellTSV(sourceCell(id,col).input)).join('\t')).join('\n'))
    }catch{notice='The browser could not copy the selected cells.';return}
    if(reads && !writeSheetToken(e.clipboardData,reads.clipboard.remember(reads.profileId(),element,rows,cols)))
      notice='Copied as text. Pasted formulas will keep their literal references.'
  }
  let pendingPaste:Promise<boolean>|undefined
  export function finishInput(){return pendingPaste ?? Promise.resolve(true)}
  function paste(e:ClipboardEvent){
    if(pendingPaste){e.preventDefault();return}
    pendingPaste=receivePaste(e).finally(()=>{pasting=false;pendingPaste=undefined})
  }
  async function receivePaste(e:ClipboardEvent):Promise<boolean>{
    const clip=e.clipboardData,scope=reads?.scope()
    if(!clip || !scope || !canEdit || !draft)return false
    const token=readSheetToken(clip)
    e.preventDefault()
    const d=draft,startR=r,startC=c
    try{
      const internal=token && reads?.clipboard.paste(token,reads.profileId(),element,elements,info,r,c,d.patch)
      if(internal)d.patch=internal
      else{
        if(!Array.from(clip.types).includes('text/plain'))throw Error('The clipboard does not contain text cells.')
        const data=pasteRows(clip.getData('text/plain')),height=data.length,width=Math.max(...data.map(line=>line.length))
        if(r+height>info.rows.length || c+width>info.columns.length)throw Error('Paste exceeds the grid. Add rows or columns first.')
        const rows=info.rows.slice(r,r+height),cols=info.columns.slice(c,c+width)
        pasting=true
        const original=d.patch
        const saved=await readWindow(element.sheet,{rows,columns:cols},element.contentRevision,(r,c,h,w)=>sheetPage(scope,element.focusId,element.id,r,c,h,w))
        if(draft!==d || d.patch!==original || startR!==r || startC!==c || !grid?.isConnected)throw Error('The destination changed. Paste again in the selected cell.')
        d.patch=pasteExternal(d.patch,data,rows,cols,saved)
      }
      rememberInput()
      notice='Pasted. Apply to calculate.'
      return true
    }catch(error){notice=calculationLimit(error)?calculationLimitMessage:(error as Error).message;return false}
  }
  function axis(axis:'row'|'column',action:SheetAxisEdit['action']){
    if(!draft || !canEdit)return
    const isRow=axis==='row',items=isRow?info.rows:info.columns,index=isRow?r:c
    const limit=isRow?4096:256
    if(action==='insert' && items.length>=limit || action==='delete' && items.length===1){notice='Grid dimension limit reached.';return}
    if(action==='move' && (!Number.isInteger(moveTo) || moveTo<1 || moveTo>items.length)){notice='Choose a position within this axis.';return}
    if(draft.patch.axes.length>=batchLimit){notice='Apply before making more structural changes.';return}
    if(action==='resize' && (!Number.isInteger(size) || size<8 || size>4096)){notice='Enter a size from 8 to 4,096 logical units.';return}
    const id=action==='insert'?browserUUID():items[index].id
    const op:SheetAxisEdit={axis,action,id,...(action==='insert'?{index:index+1}:action==='move'?{index:moveTo-1}:action==='resize'?{size}:{})}
    let patch=draft.patch
    if(action==='delete'){
      const uses=(p:{rowId:string;columnId:string})=>(isRow?p.rowId:p.columnId)===id
      patch={...patch,cells:patch.cells.filter(p=>!uses(p)),copies:patch.copies?.filter(p=>!uses(p) && ('sourceElementId' in p && p.sourceElementId!==element.id || (isRow?p.sourceRow:p.sourceColumn)!==id))}
      const next=items[index+1] ?? items[index-1]
      if(isRow)activeRow=anchorRow=next.id;else activeColumn=anchorColumn=next.id
    }
    draft.patch={...patch,axes:[...patch.axes,op]};rememberInput();notice=''
  }
  function link(source:SourceBinding){
    const name=alias.trim().toUpperCase()
    if(!/^[A-Z_][A-Z0-9_]{0,31}$/.test(name) || name==='TRUE' || name==='FALSE' || /^\$?[A-Z]+\d+$/.test(name)){notice='Choose a formula name such as RATE.';return}
    editValue(active,{sources:{...active.sources,[name]:source},input:active.input || '='+name})
  }
  function format(change:Partial<CellFormat>){editValue(active,{format:{...active.format,...change}})}
  $effect(()=>{
    if(initialSelection && draft && info.rows.length && info.columns.length)initialSelection({kind:'sheet',elementId:element.id,columnId:info.columns[selection.c2].id,rowId:info.rows[selection.r1].id,endRowId:info.rows[selection.r2].id,endColumnId:info.columns[selection.c2].id},selection.c1===selection.c2?undefined:info.columns[selection.c1].id)
  })
</script>
<div class="sheet">
  {#if draft}
    <label class="formula">{columnName(c)}{r+1} <input data-role={'formula-'+element.id} aria-label="Formula line" disabled={disabled} readonly={!ready || pasting} value={active.input} oninput={e=>editValue(active,{input:e.currentTarget.value})}/></label>
  {/if}
  {#if limitedPage}<small role="status">{calculationLimitMessage}</small>{/if}
  {#if readMessage}<small role="status">{readMessage} {#if draft && !ready}<button type="button" onclick={()=>retry++}>Retry cells</button>{/if}</small>{/if}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="grid" bind:this={grid} onkeydown={key} oncopy={copy} onpaste={paste} onpointermove={drag} onpointerup={end} onpointercancel={end} onlostpointercapture={end}>
    <table aria-label="Spreadsheet"><thead><tr><th></th>{#each visible.columns as col,j}<th style:width={col.size+'px'}>{columnName(left+j)}</th>{/each}</tr></thead>
      <tbody>{#each visible.rows as row,i (row.id)}<tr style:height={row.size+'px'}><th>{top+i+1}</th>{#each visible.columns as col,j (col.id)}
        {@const k=cellKey(row.id,col.id)}{@const cell=sourceCell(row.id,col.id)}{@const format=cell.format}
        <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
        <td data-sheet-row={top+i} data-sheet-column={left+j} class:selected={draft && top+i>=selection.r1 && top+i<=selection.r2 && left+j>=selection.c1 && left+j<=selection.c2} style:min-width={col.size+'px'} style:text-align={format?.align}
          style:font-weight={format?.bold?'bold':undefined} style:font-style={format?.italic?'italic':undefined} onpointerdown={e=>start(e,top+i,left+j)}>
          {#if draft && row.id===rowId && col.id===colId}
            <input bind:this={input} data-role={'cell-'+element.id+'-'+rowId+'-'+colId} aria-label={'Cell '+columnName(c)+(r+1)} disabled={disabled} readonly={!ready || pasting} value={cell.input} oninput={e=>editValue(cell,{input:e.currentTarget.value})}/>
          {:else if cellEdits.has(k)}{cell.input}{:else if copyEdits.has(k)}Pending copy{:else}{scalarText(cells.get(k)?.value,format)}{/if}
        </td>{/each}</tr>{/each}</tbody></table>
  </div>
  {#if draft}
    <small>Result {scalarText(cells.get(cellKey(rowId,colId))?.value,active.format) || '—'}{#if draft.patch.cells.length || draft.patch.axes.length || draft.patch.copies?.length} · Unapplied changes{/if}</small>
    <fieldset disabled={disabled}><legend>Navigate grid</legend>
      <label>Go to cell <input bind:value={jump} placeholder="A1" onkeydown={e=>{if(e.key==='Enter' && !e.isComposing){e.preventDefault();selectAddress()}}}/></label><button onclick={selectAddress}>Go</button>
    </fieldset>
    <details><summary>Cell and grid options</summary><fieldset disabled={!canEdit}><legend>Format cell</legend>
      <button aria-pressed={!!active.format?.bold} onclick={()=>format({bold:!active.format?.bold})}>Bold</button>
      <button aria-pressed={!!active.format?.italic} onclick={()=>format({italic:!active.format?.italic})}>Italic</button>
      <label>Align <select value={active.format?.align ?? 'left'} onchange={e=>format({align:e.currentTarget.value as CellFormat['align']})}>{#each ['left','center','right'] as a}<option>{a}</option>{/each}</select></label>
      <label>Number <select value={active.format?.number ?? 'general'} onchange={e=>format({number:e.currentTarget.value as CellFormat['number']})}>{#each ['general','fixed2','percent'] as n}<option>{n}</option>{/each}</select></label>
    </fieldset>
    <fieldset disabled={!canEdit}><legend>Structure</legend><label>Move to position <input type="number" min="1" value={draft.controls?.moveTo ?? 1} oninput={e=>rememberInput({moveTo:e.currentTarget.value})}/></label><label>Size <input type="number" min="8" max="4096" value={draft.controls?.size ?? 96} oninput={e=>rememberInput({size:e.currentTarget.value})}/></label>
      {#each ['row','column'] as a}{#each ['insert','delete','move','resize'] as op}<button onclick={()=>axis(a as 'row'|'column',op as SheetAxisEdit['action'])}>{op} {a}</button>{/each}{/each}
    </fieldset>
    <label>Formula name <input value={alias} oninput={e=>rememberInput({alias:e.currentTarget.value})}/></label>
    <CalculationSource bind:selection={()=>draft?.controls?.source,value=>rememberInput({source:value})} {elements} exclude={element.id} disabled={!canEdit} choose={link}/>
    {#each Object.entries(active.sources ?? {}) as [name,b]}<div>{name} · {#if b.kind==='entity'}<EntityBindingLabel binding={b}/>{:else}{b.kind}{/if} <button disabled={!canEdit} onclick={()=>{const sources={...active.sources};delete sources[name];editValue(active,{sources})}}>Remove binding</button></div>{/each}
    </details>
    {#if notice}<span role="status">{notice}</span>{/if}
  {/if}
</div>
<style>.sheet{height:100%;overflow:auto;box-sizing:border-box;text-align:left;font:13px system-ui;color:var(--ink)}.grid{max-width:100%;overflow:auto}.grid table{border-collapse:collapse;table-layout:fixed}.grid th,.grid td{border:1px solid var(--line);padding:0 .2rem;white-space:pre;overflow:hidden}.grid th{background:var(--paper);font-weight:600}.grid td.selected{outline:1px solid var(--accent);outline-offset:-1px}.grid td input{width:100%;min-width:0;border:0;background:transparent;color:inherit;font:inherit;text-align:inherit}.formula{display:flex;align-items:center;gap:.4rem}.formula input{flex:1;min-width:0}.sheet fieldset{min-width:0;padding:.3rem;border:1px solid var(--line)}.sheet label{margin:.15rem}.sheet input[type=number]{width:5rem}</style>
