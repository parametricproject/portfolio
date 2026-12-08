import {getContext} from 'svelte'
import type {FocusScope} from './focus-contract'

import type {SheetClipboard} from './sheet-clipboard'

export const calculationContext=Symbol('Project calculation reads')
interface Reads {clipboard:SheetClipboard;profileId:()=>string;scope:()=>FocusScope|undefined;generation:(focusId:string)=>unknown;expired:()=>void}
export function calculationReads(){return getContext<Reads|undefined>(calculationContext)}
