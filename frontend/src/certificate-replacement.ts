// SPDX-License-Identifier: Apache-2.0
import {RequestError} from './request-error.ts'

export function normalizeCertificateFingerprint(value:unknown){
  return typeof value==='string' && /^[a-f0-9]{64}$/i.test(value)?value.toLowerCase():undefined
}

export async function submittedCertificateFingerprint(chain:string){
  const leaf=/^-----BEGIN CERTIFICATE-----[ \t]*\r?\n([A-Za-z0-9+/=\r\n \t]+)^-----END CERTIFICATE-----[ \t]*\r?$/m.exec(chain)
  if(!leaf)return undefined
  try{
    const der=Uint8Array.from(atob(leaf[1]),character=>character.charCodeAt(0))
    const digest=await crypto.subtle.digest('SHA-256',der)
    return Array.from(new Uint8Array(digest),byte=>byte.toString(16).padStart(2,'0')).join('')
  }catch{return undefined}
}

export function certificateReplacementFailure(error:unknown){
  if(error instanceof RequestError){
    if(error.status===503 && error.message==='certificate_durability_uncertain')return 'durability-uncertain'
    if(error.status===503 && error.message==='certificate_not_published')return 'rejected'
    if([400,401,403,404,405,413,415,422,429].includes(error.status))return 'rejected'
  }
  return 'response-unconfirmed'
}
