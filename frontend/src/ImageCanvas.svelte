<script lang="ts">
  import {getContext,onMount} from 'svelte'
  import type {ImageContent} from './focus-contract'
  import {ImagePreviews,imageContext} from './image-previews'
  import {projectSources} from './project-sources.svelte'
  import {imageFrame} from './visual-geometry'
  let {image,full=false,measured}:{image:ImageContent;full?:boolean;measured?:(width:number,height:number)=>void}=$props()
  const cache=getContext<ImagePreviews>(imageContext),sources=projectSources()
  let canvas!:HTMLCanvasElement,box!:HTMLDivElement
  let size=$state({width:0,height:0}),visible=$state(false),status=$state('Loading image')
  let catalog=$derived(sources.all?.())
  let source=$derived(catalog?.find(row=>row.id===image.sourceId))
  onMount(()=>{
    const measure=()=>size={width:box.clientWidth,height:box.clientHeight}
    measure()
    const resize=new ResizeObserver(measure);resize.observe(box)
    const observer=new IntersectionObserver(entries=>visible=entries.some(e=>e.isIntersecting));observer.observe(box)
    return ()=>{resize.disconnect();observer.disconnect()}
  })
  $effect(()=>{
    const id=image.sourceId,revision=source?.revision,dimensions=size,shown=visible,showFull=full
    const crop={...image.crop},fit=image.fit
    if(!canvas || !cache || !dimensions.width || !dimensions.height || !shown){
      if(canvas){canvas.width=1;canvas.height=1}
      return
    }
    if(catalog && !source){canvas.width=1;canvas.height=1;status='Image unavailable';return}
    const lease=cache.acquire(id,revision),target=canvas
    let live=true
    status='Loading image'
    target.width=1;target.height=1
    void lease.ready.then(({bitmap,width,height})=>{
      if(!live || !lease.current())return
      measured?.(width,height)
      const scale=Math.min(1,1024/dimensions.width,1024/dimensions.height)
      target.width=Math.max(1,Math.round(dimensions.width*scale));target.height=Math.max(1,Math.round(dimensions.height*scale))
      const g=target.getContext('2d')
      if(!g)throw new Error('Canvas unavailable')
      const region=showFull?{x:0,y:0,width:1,height:1}:crop
      const dest=imageFrame(dimensions.width,dimensions.height,width,height,{...image,crop:region,fit:showFull?'contain':fit})
      g.scale(target.width/dimensions.width,target.height/dimensions.height)
      g.drawImage(bitmap,region.x*bitmap.width,region.y*bitmap.height,region.width*bitmap.width,region.height*bitmap.height,dest.x,dest.y,dest.width,dest.height)
      status=''
    }).catch(()=>{if(live)status='Image unavailable'}).finally(lease.release)
    return ()=>{live=false;lease.release()}
  })
</script>
<div class="image" bind:this={box} role="img" aria-label={source?.name ?? 'Managed image'}>
  <canvas style:opacity={full?1:image.opacity} bind:this={canvas} width="1" height="1"></canvas>
  {#if status}<span>{status}</span>{/if}
</div>
<style>
  .image {position:relative;width:100%;height:100%;overflow:hidden}.image canvas {display:block;width:100%;height:100%}
  span {position:absolute;inset:0;display:grid;place-content:center;font:inherit}
</style>
