<script lang="ts">
  import ProjectEntityPicker from './ProjectEntityPicker.svelte'
  import {projectSources} from './project-sources.svelte'
  import type {Marks} from './text-format'
  let {disabled,format,insert}:{disabled:boolean;format:(style:Marks,paragraph?:boolean)=>void;insert:(id:string)=>void}=$props()
  const sources=projectSources()
  let attributeOwner=$state('')
  let choices=$derived(sources.choices().filter(s=>s.kind==='file' || s.kind==='attribute' && s.parentId===attributeOwner))
  let source=$state(''),size=$state(16),color=$state('#202020')
</script>

<fieldset {disabled}>
  <legend>Text formatting</legend>
  <div class="marks">
    <button title="Bold" aria-label="Bold" onclick={()=>format({bold:true})}><b>B</b></button>
    <button title="Italic" aria-label="Italic" onclick={()=>format({italic:true})}><i>I</i></button>
    <button title="Underline" aria-label="Underline" onclick={()=>format({underline:true})}><u>U</u></button>
  </div>
  <label>Heading <select value="" onchange={e=>{const n=Number(e.currentTarget.value);format({heading:n ? n as 1|2|3 : undefined},true);e.currentTarget.value=''}}>
    <option value="" disabled>Choose</option><option value="0">Body</option>{#each [1,2,3] as n}<option value={n}>Heading {n}</option>{/each}
  </select></label>
  <label>List <select value="" onchange={e=>{const value=e.currentTarget.value;format({list:value==='none'?undefined:value as 'bullet'|'number'},true);e.currentTarget.value=''}}>
    <option value="" disabled>Choose</option><option value="none">None</option><option value="bullet">Bullets</option><option value="number">Numbers</option>
  </select></label>
  <label>Align text <select value="" onchange={e=>{format({align:e.currentTarget.value as 'left'|'center'|'right'},true);e.currentTarget.value=''}}>
    <option value="" disabled>Choose</option>{#each ['left','center','right'] as edge}<option value={edge}>{edge}</option>{/each}
  </select></label>
  <label>Size <input type="number" min="8" max="96" bind:value={size}/></label>
  <button disabled={!Number.isInteger(size) || size<8 || size>96} onclick={()=>format({size})}>Apply size</button>
  <label>Color <input type="color" bind:value={color}/></label><button onclick={()=>format({color})}>Apply color</button>
  <ProjectEntityPicker label="Insert Entity reference" {disabled} onSelect={entity=>insert(entity.id)}/>
  <ProjectEntityPicker label="Choose Entity for attribute" {disabled} onSelect={entity=>{attributeOwner=entity.id;source=''}}/>
  <label>File or attribute <select bind:value={source}>
    <option value="">Choose source</option>
    {#each choices as item (item.id)}<option value={item.id}>{sources.option(item)}</option>{/each}
  </select></label>
  <button disabled={!choices.some(s=>s.id===source)} onclick={()=>insert(source)}>Insert reference</button>
</fieldset>
<style>
  fieldset {min-width:0;margin:.5rem 0;padding:.4rem;border:1px solid var(--line)}
  label {display:block;margin:.25rem 0}select,input {max-width:100%}input[type=number] {width:4rem}
  button {padding:.2rem .4rem}.marks {display:flex;gap:.2rem}
</style>
