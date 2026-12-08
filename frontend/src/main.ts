import { mount } from 'svelte'
import App from './App.svelte'
import PersistentOverlay from './PersistentOverlay.svelte'
import {readOwnerStatus} from './primary-client'
import './menu.css'

const target=document.querySelector('main')!
async function start(){
  try{
    const ownerStatus=await readOwnerStatus()
    target.replaceChildren()
    mount(App,{target,props:{persistentOverlay:PersistentOverlay,ownerStatus}})
  }catch{
    const panel=document.createElement('section')
    panel.className='unlock'
    const heading=document.createElement('h1')
    heading.textContent='Could not reach Portfolio'
    const retry=document.createElement('button')
    retry.textContent='Retry connection'
    retry.onclick=()=>{
      retry.disabled=true
      void start()
    }
    panel.append(heading,retry)
    target.replaceChildren(panel)
    retry.focus()
  }
}
void start()
