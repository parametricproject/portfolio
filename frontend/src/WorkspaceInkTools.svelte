<script lang="ts">
  import DrawStyle from './DrawStyle.svelte'
  import type {DrawContent} from './focus-contract'
  import type {InkTool} from './workspace-ink'
  import type {InkSession} from './workspace-ink-session.svelte'
  let {session,disabled,tool=$bindable(),brushes=$bindable(),radius=$bindable()}:{
    session:InkSession;disabled:boolean;tool:InkTool;brushes:Record<DrawContent['kind'],DrawContent>;radius:number
  }=$props()
  let last=$state<Exclude<InkTool,'navigate'>>('freehand')
  function select(next:InkTool){
    if(next!=='navigate')last=next
    tool=next
  }
  const tools=[['navigate','Navigate'],['freehand','Marker'],['line','Line'],['arrow','Arrow'],['rectangle','Rectangle'],['ellipse','Ellipse'],['erase','Eraser']] as const
  function history(action:'undo'|'redo'){
    if(!disabled && session.layer)void session.change(session.layer.revision,{action})
  }
</script>
<fieldset {disabled}>
  <legend>Whiteboard</legend>
  <button data-role="ink-draw" aria-pressed={tool!=='navigate'} onclick={()=>select(tool==='navigate'?last:'navigate')}>Draw</button>
  {#if tool!=='navigate'}<label>Tool <select data-role="ink-tool" value={tool} onchange={e=>select(e.currentTarget.value as InkTool)}>
    {#each tools as [kind,label]}<option value={kind}>{label}</option>{/each}
  </select></label>{/if}
  {#if tool==='erase'}
    <label>Eraser radius <input type="range" min="2" max="48" step="1" bind:value={radius}/><output>{radius}</output></label>
  {:else if tool!=='navigate'}
    <DrawStyle bind:draw={brushes[tool]} scope={'workspace-'+tool}/>
  {/if}
  <div class="history" role="group" aria-label="Drawing history">
    <button disabled={session.busy || !session.ready || !session.layer?.canUndo} onclick={()=>history('undo')}>Undo</button>
    <button disabled={session.busy || !session.ready || !session.layer?.canRedo} onclick={()=>history('redo')}>Redo</button>
  </div>
  {#if session.full}<p role="status">Saving drawings…</p>{/if}
  {#if session.notice}<p role="status">{session.notice}</p>{/if}
  {#if !session.busy && !session.ready && session.notice}<button onclick={()=>session.refresh()}>Reload drawings</button>{/if}
</fieldset>
<style>
  fieldset {min-width:0;padding:.35rem;margin:.5rem 0;border:1px solid var(--line)}
  legend {font-weight:600}
  button[aria-pressed=true] {outline:2px solid var(--accent)}
  select,input {max-width:100%}
  .history {display:flex;gap:.35rem;flex-wrap:wrap;margin-top:.35rem}
  p {font-size:.85rem;overflow-wrap:anywhere}
</style>
