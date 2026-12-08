// Menu positions are transient. Each ancestor keeps its selected row while its
// child directory is open. Fixtures never enter profile storage.
export interface Entry { label: string; icon?:'directory'|'text'|'url'|'project'|'milestone'; children?: Entry[]; id?: string }
export const entryIcons = {
  milestone: 'M5 22V3m0 1h14l-3 5 3 5H5',
  project: 'M3 7h18v13H3z M8 7V4h8v3 M10 12h4',
  directory: 'M2 7V5a1 1 0 0 1 1-1h6l3 3h9a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1V7Zm0 3h20',
  text: 'M5 2h9l5 5v15H5z M14 2v6h5 M8 12h8 M8 16h7',
  url: 'm10 14 4-4 M8 11l-3 3a4 4 0 0 0 6 6l3-3 M16 13l3-3a4 4 0 0 0-6-6l-3 3',
}
const rows = (...labels: string[]): Entry[] => labels.map(label => ({label}))

export const categories = [
  {label: 'Profile', entries: rows('Display name', 'Session', 'Manage profiles')},
  {label: 'Settings', entries: rows('Keyboard', 'Storage', 'Overlay', 'Notifications', 'Application information', 'Retained drafts')},
  {label: 'Reminders', entries: rows('Upcoming', 'Unscheduled', 'Completed')},
  {label: 'Notes', entries: rows()},
  {label: 'Projects', entries: rows()},
  {label: 'Skills', entries: rows()},
  {label: 'Interests', entries: rows()}
]

export type Selection = {category: number; path: number[]}
export const root = (category: number): Selection => ({category, path: [0]})

export function view(at: Selection, catalog=categories) {
  let entries = catalog[at.category].entries
  const parents: Entry[] = []
  for (const index of at.path.slice(0,-1)) {
    const parent = entries[index]
    parents.push(parent)
    entries = parent.children!
  }
  const index = at.path[at.path.length - 1]
  const selected: Entry | undefined = entries[index]
  return {entries, parents, index, selected}
}

// Activating a settings or session row enters its panel. Lifecycle decisions
// belong to the explicit controls inside that panel.
export function activationTarget(at: Selection, catalog=categories) {
  const {selected} = view(at,catalog)
  if (selected?.children) return 'directory'
  if (catalog[at.category].label === 'Profile' && selected?.label === 'Display name') return 'rename'
  return 'panel'
}

export function choose(at: Selection, index: number, catalog=categories): Selection {
  if (at.path.at(-1) === index || !view(at,catalog).entries[index]) return at
  return {...at, path: [...at.path.slice(0,-1), index]}
}

export function open(at: Selection, catalog=categories): Selection {
  return view(at,catalog).selected?.children ? {...at, path: [...at.path, 0]} : at
}

export function back(at: Selection): Selection {
  return at.path.length > 1 ? {...at, path: at.path.slice(0,-1)} : at
}

export function move(at: Selection, key: string, catalog=categories): Selection {
  const delta = key === 'ArrowLeft' || key === 'ArrowUp' ? -1 : 1
  switch (key) {
    case 'ArrowUp':
    case 'ArrowDown':
      return choose(at, view(at,catalog).index + delta,catalog)
    case 'ArrowLeft':
    case 'ArrowRight':
      if (at.path.length > 1) return delta < 0 ? back(at) : open(at,catalog)
      return catalog[at.category + delta] ? root(at.category + delta) : at
    default:
      return at
  }
}

export function isTextEntry(target: EventTarget | null): boolean {
  return target instanceof HTMLElement && (target.isContentEditable || ['TEXTAREA','SELECT'].includes(target.tagName) || (target instanceof HTMLInputElement && target.type !== 'checkbox'))
}

// Storage maps each logical action to its physical key. Route the logical
// direction through both menu and overlay navigation.
export function boundKey(physical:string,bindings:Record<string,string>):string {
  return Object.keys(bindings).find(action=>bindings[action]===physical) ?? ''
}

// Native buttons retain Enter/Space and Tab. Repeats only move the cursor.
export function keyAction(event: KeyboardEvent, textEntry: boolean, overlay: boolean, menuFocused: boolean, key = event.key, creatingEntry=false) {
  if (event.defaultPrevented || event.isComposing || event.ctrlKey || event.metaKey || event.altKey) return
  if (creatingEntry && event.key==='Escape') return event.repeat?'consume':'cancelCreation'
  if (textEntry) return event.key === 'Escape' ? 'cancelEdit' : undefined
  if (event.shiftKey && key !== '/') return
  if (event.repeat && event.key === 'Enter') return 'consume'
  if (creatingEntry) {
    if (key==='Escape') return event.repeat?'consume':'cancelCreation'
    if (key==='ArrowUp' || key==='ArrowDown') return 'moveCreation'
    if (key==='ArrowLeft' || key==='ArrowRight') return 'consume'
  }
  if (key === '/') return event.repeat ? 'consume' : 'toggle'
  if (key === 'Escape') return event.repeat ? 'consume' : overlay ? 'returnMenu' : 'back'
  if (key === 'Enter' && event.key !== 'Enter' && !menuFocused) return event.repeat ? 'consume' : 'control'
  if (overlay) {
    if (key === 'ArrowLeft' || key === 'ArrowRight') return 'overlayMove'
    return
  }
  if (['ArrowLeft','ArrowRight','ArrowUp','ArrowDown'].includes(key)) return 'move'
  if (key === 'Enter' && menuFocused) return event.repeat ? 'consume' : 'activate'
}

// One deadline covers category travel, row selection and nested navigation.
export function navigationLabels(setIdle:(idle:boolean)=>void) {
  let timer:ReturnType<typeof setTimeout>
  return {
    activity(){
      clearTimeout(timer)
      setIdle(false)
      timer=setTimeout(()=>setIdle(true),5000)
    },
    dispose(){clearTimeout(timer)}
  }
}

// Entry can arrive through pointerdown, a shortcut, focusin or activation.
export function overlayVisit(notify:()=>void){
  let entered=false
  return {
    enter(){
      if(entered)return
      entered=true
      notify()
    },
    leave(){entered=false}
  }
}

export function sourceDialogKey(event:KeyboardEvent,textEntry:boolean,button:boolean,backBinding:string){
  if(event.defaultPrevented || event.isComposing || event.ctrlKey || event.metaKey || event.altKey)return
  if(event.key==='Escape' || (!textEntry && !event.shiftKey && event.key===backBinding)){
    return event.repeat?'consume':'close'
  }
  if(event.key==='Enter' && event.repeat && button)return 'consume'
}
