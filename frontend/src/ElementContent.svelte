<script lang="ts">
  import type {NativeElement} from './focus-contract'
  import SpreadsheetGrid from './SpreadsheetGrid.svelte'
  import CalculationChart from './CalculationChart.svelte'
  import DrawMark from './DrawMark.svelte'
  import ImageCanvas from './ImageCanvas.svelte'
  import ElementText from './ElementText.svelte'
  import StructuredPresentation from './StructuredPresentation.svelte'
  import WorkPresentation from './WorkPresentation.svelte'
  let {element,itemId='',rows=[],hit=false,sheetRow=0,sheetColumn=0,chartData=false}:{element:NativeElement;itemId?:string;rows?:NativeElement[];hit?:boolean;chartData?:boolean;sheetRow?:number;sheetColumn?:number}=$props()
</script>
{#if element.type==='wb05.spreadsheet'}<SpreadsheetGrid {element} readingRow={sheetRow} readingColumn={sheetColumn}/>{:else if element.type==='wb02.chart'}<CalculationChart chart={element.chart} dataTable={chartData} focusId={element.focusId} elementId={element.id} revision={element.contentRevision}/>{:else if element.type==='wb04.draw'}<DrawMark mark={element} {rows} {hit}/>{:else if element.type==='wb06.image'}<ImageCanvas image={element.image}/>{:else if element.type==='wb08.text'}<ElementText body={element.body} spans={element.spans}/>{:else if 'structured' in element}<StructuredPresentation type={element.type} value={element.structured}/>{:else}<WorkPresentation type={element.type} work={element.work} {itemId}/>{/if}
