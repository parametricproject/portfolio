import {RequestError} from './api.ts'

export function confirmedRecovery(preview:{installed:boolean;name:string},rollback:boolean,input:string){
  return !(preview.installed || rollback) || input===preview.name
}

export function recoveryCommand(review:{type:'restore'|'rollback';profile:{ticket:string;installed:boolean;name:string}},input:string){
  const {profile,type}=review
  if(!confirmedRecovery(profile,type==='rollback',input))return undefined
  return {type,ticket:profile.ticket,confirmation:profile.installed || type==='rollback' ? input : ''}
}

export function backupName(now=new Date()){
  return 'portfolio-backup-'+now.toISOString().replace(/[:.]/g,'-')+'.zip'
}

export const recoveryOutcomes={
  restored:'Portfolio applied the requested recovery.',
  resumed:'Portfolio completed an interrupted recovery at startup.',
  reverted:'Portfolio returned to the previous profile after recovery validation failed.'
} as const

export function writeBackupStream(body:ReadableStream<Uint8Array>,destination:WritableStream<Uint8Array>,
  progress:(received:number)=>void){
  let received=0
  return body.pipeThrough(new TransformStream<Uint8Array,Uint8Array>({
    transform(chunk,controller){
      received+=chunk.byteLength
      controller.enqueue(chunk)
      progress(received)
    }
  })).pipeTo(destination)
}

export function recoveryError(error:unknown,operation:string){
  if(error instanceof RequestError){
    if(error.status===503 && error.message==='profile_maintenance')return 'The profile is temporarily unavailable for maintenance. Try again when the host is ready.'
    if(error.status===401)return 'The session ended. Relaunch Portfolio before trying again.'
    if([404,409,410].includes(error.status))return 'Recovery state changed. Review the backup or rollback again before continuing.'
    if(error.status===413)return 'This backup exceeds the supported size or available storage.'
    if(error.status===507)return 'There is insufficient storage to complete this operation.'
    if(error.status===400 || error.status===415)return 'Portfolio could not validate this recovery request or archive.'
  }
  return `Could not ${operation}. Check available storage and try again.`
}
