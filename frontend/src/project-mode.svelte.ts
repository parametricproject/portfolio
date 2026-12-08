// Local to one Project environment. A pending draft decision owns the switch.
export class ProjectMode {
  #current=$state<'build'|'view'>('build')
  get current(){return this.#current}
  pending=$state(false)

  async change(next:string,prepare:()=>Promise<boolean>) {
    if(this.pending || next===this.current || (next!=='view' && next!=='build'))return false
    this.pending=true
    try{
      if(!await prepare())return false
      this.#current=next
      return true
    }finally{this.pending=false}
  }
}
