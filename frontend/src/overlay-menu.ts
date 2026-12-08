interface MenuReturn {
  projectId:string
  unfinishedProject?:boolean
  confirm:(message:string)=>boolean
  resume:()=>void
  onMenu:(discardConfirmed?:boolean)=>Promise<void>
}

export function overlayMenuAction(setPending:(pending:boolean)=>void){
  let pending=false
  return async ({projectId,unfinishedProject,confirm,resume,onMenu}:MenuReturn)=>{
    if(pending)return
    pending=true
    setPending(true)
    try{
      const discard=!!projectId && !!unfinishedProject
      if(projectId && !confirm(discard
        ? 'Discard this unfinished Project and return to the System Menu?'
        : 'Return to the System Menu?')){
        resume()
        return
      }
      if(discard)await onMenu(true)
      else await onMenu()
    }finally{
      pending=false
      setPending(false)
    }
  }
}
