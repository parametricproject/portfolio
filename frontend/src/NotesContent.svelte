<script lang="ts">
  import DirectoryPanel from './DirectoryPanel.svelte'
  import ContextLinksButton from './ContextLinksButton.svelte'
  import type {DirectoryChange,DirectoryEntry} from './api'
  import type {DirectoryIndex} from './directories'
  let {index,revision=0,folder,busy,apply,leave,expired,backBinding}:{
    index:DirectoryIndex;revision?:number;folder:string;busy:boolean;apply:(input:DirectoryChange)=>Promise<boolean>;leave:()=>void;expired:()=>void;backBinding:string
  }=$props()
  let expanded=$state('')
  let activeEditor=$state<DirectoryEntry>()
  let notes=$derived.by(()=>{
    const items=[...index.nodes.values()].map(n=>n.record).filter(r=>r.kind==='text' && r.parent===folder)
    if(activeEditor && !items.some(note=>note.id===activeEditor?.id))items.push(activeEditor)
    return items
  })
  function preview(body:string,title:string){
    const text=body.trim().replace(/\s+/gu,' ')
    return text.startsWith(title)?text.slice(title.length).trimStart():text
  }
</script>

{#if folder}
  {#each notes as note (note.id)}
    <section class="note-card">
      <button class="note-heading" aria-expanded={expanded===note.id} disabled={Boolean(activeEditor)} onclick={()=>expanded=expanded===note.id?'':note.id}>{note.label}</button>
      {#if expanded===note.id}
        <DirectoryPanel {index} {revision} selected={note.id} parent={folder} treeLabel="Notes" {busy} {apply} enter={()=>{}} {leave}
          onEditing={editing=>{activeEditor=editing ? note : undefined}}/>
        <ContextLinksButton context="notes" ownerId={note.id} busy={busy || !!activeEditor} {expired} {backBinding}/>
      {:else}
        {#if preview(note.body,note.label)}<p class="note-preview">{preview(note.body,note.label)}</p>{/if}<small>Edited {new Date(note.modifiedAt!).toLocaleString()}</small>
      {/if}
    </section>
  {/each}
  <DirectoryPanel {index} {revision} selected="" parent={folder} treeLabel="Notes" noteAuthor {busy} {apply} enter={()=>{}} {leave}/>
{/if}
