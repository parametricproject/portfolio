export const sourceFileLimit=1024*1024

export async function encodeSourceFile(file:Pick<File,'size'|'arrayBuffer'>){
  if(file.size>sourceFileLimit)throw new Error('Choose a file no larger than 1 MiB.')
  const bytes=new Uint8Array(await file.arrayBuffer())
  if(bytes.length>sourceFileLimit)throw new Error('Choose a file no larger than 1 MiB.')
  let binary=''
  for(let start=0;start<bytes.length;start+=16384){
    binary+=String.fromCharCode(...bytes.subarray(start,start+16384))
  }
  return btoa(binary)
}

export function decodeSourceFile(data:string){
  if(data.length>Math.ceil(sourceFileLimit/3)*4)throw new Error('The downloaded file exceeds 1 MiB.')
  const binary=atob(data)
  if(binary.length>sourceFileLimit)throw new Error('The downloaded file exceeds 1 MiB.')
  const bytes=Uint8Array.from(binary,byte=>byte.charCodeAt(0))
  return new Blob([bytes],{type:'application/octet-stream'})
}

export function sourceDownloadName(name:string){
  const safe=name.replace(/[\/\\\x00-\x1f\x7f]/g,'_').trim()
  return safe && safe!=='.' && safe!=='..' ? safe : 'download'
}
