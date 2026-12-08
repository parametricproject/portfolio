import {RequestError} from './api.ts'

export async function refreshQuickNote(refresh:()=>Promise<void>,expired:()=>void){
  try{
    await refresh()
    return true
  }catch(err){
    if(err instanceof RequestError && err.status===401)expired()
    return false
  }
}

export async function commitQuickNote(commit:()=>Promise<unknown>,refresh:()=>Promise<void>,expired:()=>void,onCommitted?:()=>void){
  try{
    await commit()
  }catch(err){
    if(err instanceof RequestError){
      if(err.status===401){
        expired()
        return 'expired'
      }
      if(err.status===409 || err.status===400){
        await refreshQuickNote(refresh,expired)
        return err.status===409?'conflict':'invalid'
      }
    }
    return 'failed'
  }
  onCommitted?.()
  return await refreshQuickNote(refresh,expired)?'saved':'refresh-needed'
}
