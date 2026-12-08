<script lang="ts">
  import {validTableSize} from './element-geometry'
  import {validSheetSize} from './sheet-grid'
  let {sheet=false,rowCount=$bindable(),columnCount=$bindable(),disabled=false,choose,label='Insert Table'}:{
    sheet?:boolean;rowCount:number;columnCount:number;disabled?:boolean;choose:()=>void;label?:string
  }=$props()
  const sizes=[1,2,3,4]
  let hover=$state<{rows:number;columns:number}>()
  function pick(rows:number,columns:number){
    if(disabled)return
    rowCount=rows;columnCount=columns
    choose()
  }
</script>
<fieldset class="size-picker" {disabled}><legend>{sheet?'Spreadsheet':'Table'} size</legend>
  <div class="grid" onpointerleave={()=>hover=undefined}>
    {#each sizes as rows}{#each sizes as columns}
      <button type="button" tabindex="-1" class:filled={rows<=(hover?.rows ?? rowCount) && columns<=(hover?.columns ?? columnCount)}
        aria-label={label+' with '+rows+' rows and '+columns+' columns'} onpointerenter={()=>hover={rows,columns}}
        onclick={()=>pick(rows,columns)}></button>
    {/each}{/each}
  </div>
  <div class="counts"><label>Rows <input data-role="table-size-rows" type="number" min="1" max={sheet?4096:32} step="1" bind:value={rowCount}/></label>
    <label>Columns <input data-role="table-size-columns" type="number" min="1" max={sheet?256:32} step="1" bind:value={columnCount}/></label>
    <button type="button" disabled={!(sheet?validSheetSize(rowCount,columnCount):validTableSize(rowCount,columnCount))} onclick={choose}>{label}</button>
  </div>
</fieldset>
<style>
  .size-picker {display:flex;align-items:center;flex-wrap:wrap;gap:.5rem;min-width:0;margin:.25rem 0;padding:.35rem;border:1px solid var(--line)}
  .grid {display:grid;grid-template-columns:repeat(4,1.25rem);gap:2px}
  .grid button {width:1.25rem;height:1.25rem;padding:0;border:1px solid var(--line);border-radius:0;background:var(--paper)}
  .grid .filled {background:var(--accent)}
  .counts {display:grid;gap:.2rem}.counts label {display:flex;justify-content:space-between;align-items:center;gap:.25rem}
  input {width:3.5rem}
</style>
