// A held Back must not dismiss the next surface after the first one closes.
export function handleProjectBack(event:KeyboardEvent,bindings:Record<string,string>,textEntry:boolean,overlay:boolean,cancel:()=>boolean){
  if(overlay || event.defaultPrevented || event.isComposing || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey)return false
  if(event.key!=='Escape' && (textEntry || event.key!==bindings.Escape))return false
  if(!event.repeat && !cancel())return false
  event.preventDefault()
  event.stopPropagation()
  return true
}
