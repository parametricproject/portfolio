<script lang="ts">
  let {left,top,scale,side,create}:{
    left:number;top:number;scale:number;side:string;create:()=>void
  }=$props()
  let press:{id:number;x:number;y:number}|undefined
  let dragged=false
  function down(event:PointerEvent){
    if(!event.isPrimary || event.button!==0)return
    press={id:event.pointerId,x:event.clientX,y:event.clientY}
    dragged=false
  }
  function track(event:PointerEvent){
    if(press?.id===event.pointerId && Math.hypot(event.clientX-press.x,event.clientY-press.y)>5)dragged=true
  }
  function activate(event:MouseEvent){
    if(!event.detail || !dragged)create()
    press=undefined
  }
</script>

<div class="guide" style:left={left+'px'} style:top={top+'px'} style:width={480*scale+'px'} style:height={320*scale+'px'}>
  <button type="button" aria-label={'Create Focus '+side+' of selected Focus'} onpointerdown={down} onpointermove={track}
    onpointerup={track} onpointercancel={()=>{dragged=true;press=undefined}} onclick={activate}>+</button>
</div>

<style>
  .guide {position:absolute;pointer-events:none;display:grid;place-items:center;border:2px dashed var(--line);border-radius:.35rem}
  .guide button {pointer-events:auto;padding:.15rem .55rem;color:var(--accent);line-height:1.3;font-size:1.4rem}
</style>
