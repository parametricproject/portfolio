import type {LogicalRect,ElementRecord} from './focus-contract'

import {visualBounds} from './visual-geometry.ts'

export interface ExpandedCamera {x:number;y:number;scale:number}
export interface SurfaceSize {width:number;height:number}
const margin=12

export function compositionBounds(elements:ElementRecord[]):LogicalRect {
  if(!elements.length)return {x:0,y:0,width:1,height:1}
  let {x,y,width,height}=visualBounds(elements[0],elements)
  let right=x+width,bottom=y+height
  for(const row of elements){
    const rect=visualBounds(row,elements)
    x=Math.min(x,rect.x);y=Math.min(y,rect.y)
    right=Math.max(right,rect.x+rect.width);bottom=Math.max(bottom,rect.y+rect.height)
  }
  return {x,y,width:Math.max(1,right-x),height:Math.max(1,bottom-y)}
}

function fitScale(bounds:LogicalRect,size:SurfaceSize){
  return Math.min(1,Math.max(1,size.width-2*margin)/bounds.width,Math.max(1,size.height-2*margin)/bounds.height)
}

export function constrainCamera(camera:ExpandedCamera,bounds:LogicalRect,size:SurfaceSize):ExpandedCamera {
  const {scale}=camera
  function axis(start:number,length:number,pixels:number,origin:number){
    const visible=pixels/scale,extra=margin/scale
    if(length+2*extra<=visible)return start+(length-visible)/2
    return Math.max(start-extra,Math.min(start+length+extra-visible,origin))
  }
  return {x:axis(bounds.x,bounds.width,size.width,camera.x),y:axis(bounds.y,bounds.height,size.height,camera.y),scale}
}

export function fitComposition(bounds:LogicalRect,size:SurfaceSize):ExpandedCamera {
  const scale=fitScale(bounds,size)
  return {x:bounds.x+(bounds.width-size.width/scale)/2,y:bounds.y+(bounds.height-size.height/scale)/2,scale}
}

export function zoomComposition(camera:ExpandedCamera,bounds:LogicalRect,size:SurfaceSize,factor:number,px:number,py:number){
  const scale=Math.max(fitScale(bounds,size),Math.min(8,camera.scale*factor))
  const shift=1/camera.scale-1/scale
  return constrainCamera({x:camera.x+px*shift,y:camera.y+py*shift,scale},bounds,size)
}
