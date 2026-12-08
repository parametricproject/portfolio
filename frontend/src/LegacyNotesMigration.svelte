<script lang="ts">
  import type {DirectoryIndex} from './directories'
  import type {DirectoryChange} from './api'
  let {index,busy,apply}:{index:DirectoryIndex;busy:boolean;apply:(change:DirectoryChange)=>Promise<void>}=$props()
  let loose=$derived([...index.nodes.values()].map(n=>n.record).filter(r=>r.kind==='text' && !r.parent))
  let target=$state('')
  function directoryPath(id:string){
    const labels:string[]=[]
    for(let n=index.nodes.get(id);n;n=index.nodes.get(n.record.parent))labels.unshift(n.record.label)
    return labels.join(' › ')
  }
</script>

{#if loose.length}
  <details>
    <summary>Resolve earlier Notes migration ({loose.length})</summary>
    <p>These notes were saved before directories were required. Choose where to file each one.</p>
    {#if ![...index.nodes.values()].some(n=>n.record.kind==='directory')}
      <p>Create a directory with + in Notes, then return to Settings → Storage.</p>
    {/if}
    <label>Destination <select bind:value={target}><option value="">Choose a directory</option>
      {#each index.nodes.values() as node}
        {#if node.record.kind==='directory'}
          <option value={node.record.id}>{directoryPath(node.record.id)}</option>
        {/if}
      {/each}
    </select></label>
    {#each loose as note (note.id)}
      <section class="note-card"><strong>{note.label}</strong>
        <p>Original title: {note.originalTitle}</p><p class="entry-text">{note.body}</p>
        <button disabled={!target || busy} onclick={()=>apply({action:'move',id:note.id,parent:target})}>File in selected directory</button>
      </section>
    {/each}
  </details>
{/if}
