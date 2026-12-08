<script lang="ts">
  let {apply,done,cancel,canApply,canFinish,disabled}:{
    apply:()=>void;done:()=>void;cancel:()=>void;canApply:boolean;canFinish:boolean;disabled:boolean
  }=$props()
</script>

<div class="actions" role="group" aria-label="Editor actions">
  <button disabled={disabled || !canApply} onclick={apply}>Apply</button>
  <button disabled={disabled || !canFinish} onclick={done}>Done</button>
  <button {disabled} onclick={cancel}>Cancel</button>
</div>
<style>
  .actions {display:flex;flex-wrap:wrap;gap:.35rem}
  button {padding:.3rem .65rem}
</style>
