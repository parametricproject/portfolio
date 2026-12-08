import {RequestError} from './api.ts'

export function sourceFailure(error:unknown){
  if(error instanceof RequestError){
    if(error.status===401)return {message:'The session changed.',expired:true,reload:false}
    if(error.status===409 && error.message==='source_in_use')return {
      message:'This source is in use. Remove its references or dependent records before deleting it.',
      expired:false,reload:false
    }
    if(error.status===409 && error.message==='stale_revision')return {
      message:'The source changed. Review its current details before retrying.',
      expired:false,reload:true
    }
    if(error.status===404 && error.message==='source_missing')return {
      message:'This source is no longer available in the active profile.',
      expired:false,reload:true
    }
    if(error.status===404 && error.message==='source_unavailable')return {
      message:'The managed file is missing or its bytes are unavailable in this profile.',
      expired:false,reload:true
    }
    if(error.status===503 && error.message==='source_unavailable')return {
      message:'The managed file bytes are unavailable.',
      expired:false,reload:false
    }
    if(error.status===413)return {message:'The file exceeds the managed import limit.',expired:false,reload:false}
    if(error.status===507)return {message:'There is insufficient storage to transfer this file.',expired:false,reload:false}
    if(error.status===400)return {
      message:'Check the source fields, file size, and references before retrying.',
      expired:false,reload:false
    }
  }
  return {message:'Could not reach the source service. Refresh sources before retrying.',expired:false,reload:false}
}
