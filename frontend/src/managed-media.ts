export const mediaFileLimit=16*1024*1024

export function mediaBytes(bytes:number){
  for(const [unit,size] of [['GiB',1024**3],['MiB',1024**2],['KiB',1024]] as const){
    if(bytes>=size)return new Intl.NumberFormat(undefined,{maximumFractionDigits:2}).format(bytes/size)+' '+unit
  }
  return bytes.toLocaleString()+' bytes'
}

export function backupCapacity({used,limit}:{used:number;limit:number}){
  const remaining=Math.max(0,limit-used)
  const warning=used>=limit ? 'This profile is at or above the backup limit.' :
    remaining<=limit/10 ? 'This profile is approaching the backup limit.' : ''
  return {remaining,warning}
}
