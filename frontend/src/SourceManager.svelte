<script lang="ts">
  import {onMount,tick,untrack} from 'svelte'
  import {changeSource,readSources,readProfile,mediaV1,type WorkTarget} from './api'
  import type {AttributeType,NativeSource,SourceCommand} from './focus-contract'
  import {isTextEntry,sourceDialogKey} from './navigation'
  import {managedFolders} from './managed-folders'
  import {sourceFailure} from './source-errors'
  import {sourceDownloadName} from './source-import'
  import {mediaFileLimit} from './managed-media'
  import RecoveryPanel from './RecoveryPanel.svelte'
  import QualifiedSourcePicker, {type QualifiedSource} from './QualifiedSourcePicker.svelte'
  import EntityRelationships from './EntityRelationships.svelte'
  import ManagedSourceDetails from './ManagedSourceDetails.svelte'
  import {changeSourceRelationship,copyManagedFile,listSourceRelationships,searchSources} from './api'
  import {NativeDraftEditor} from './native-draft-editor.svelte'
  import NativeDraftControls from './NativeDraftControls.svelte'
  import type {DraftFields} from './native-drafts'

  let {busy,backBinding,expired,finish,canRestore,prepareRecovery,onSessionEnding,onManagedLocation}:{busy:boolean;backBinding:string;
    expired:()=>void;finish:(resume?:boolean)=>void;canRestore:boolean;prepareRecovery:()=>boolean;onSessionEnding:(ending:boolean)=>void;
    onManagedLocation?:(sourceId:string,target:WorkTarget)=>Promise<boolean>}=$props()
  let dialog:HTMLDialogElement
  let closeButton=$state<HTMLButtonElement>()
  let first=$state<HTMLElement>()
  let recoveryButton=$state<HTMLButtonElement>(),sourcesButton=$state<HTMLButtonElement>()
  let recovery=$state<RecoveryPanel>(),showRecovery=$state(false)
  let profileId=$state('')
  let discovery=$state<QualifiedSourcePicker>()
  let relationships=$state<EntityRelationships>()
  let view=$state<'sources'|'discovery'|'relationships'|'managed-search'|'managed-details'>('sources')
  let managedDetails=$state<QualifiedSource>()
  let detailPath=$state<QualifiedSource[]>([])
  let detailBack=$state<'sources'|'managed-search'>('sources')
  let detailButton=$state<HTMLButtonElement>()
  let openingLocation=$state(false)
  let locationNotice=$state('')
  let relationshipEntity=$state('')
  let viewInvoker:HTMLButtonElement|undefined
  let recoveryLocked=$derived(recovery?.canLeave()===false)
  let destinationSelect=$state<HTMLSelectElement>()
  let sources=$state<QualifiedSource[]>([])
  let ready=$state(false)
  let pending=$state(false)
  let transfer=$state<{action:'Importing file'|'Downloading file';controller:AbortController}>()
  let importNeedsRefresh=$state(false)
  let locked=$derived(busy || pending || openingLocation)
  let error=$state('')
  let notice=$state('')
  let live=true
  let mode=$state<''|'domain'|'schema'|'entity'|'attribute'|'import'|'folder'|'move'|'copy'|'update'|'delete'>('')
  let target=$state<QualifiedSource>()
  let current=$derived(sources.find(source=>source.id===target?.id))
  let stale=$derived(!!target && current?.revision!==target.revision)
  let blockedDelete=$derived(mode==='delete' && target?.kind==='folder' && managed.nonempty(target.id))
  const types:AttributeType[]=['text','integer','decimal','boolean','date']
  let domains=$derived(sources.filter(source=>source.kind==='domain'))
  let entities=$derived(sources.filter(source=>source.kind==='entity'))
  let managed=$derived(managedFolders(sources))
  let destination=$state('')
  let locations=$derived(managed.destinations(mode==='move'?target?.id ?? '':''))
  let moveCommand=$derived(mode==='move' && target ? managed.move(target,destination) : undefined)
  let validDestination=$derived(!destination || locations.some(folder=>folder.id===destination))
  let name=$state(''),key=$state(''),aliases=$state<string[]>([]),domain=$state(''),parentId=$state(''),value=$state('')
  let editsKey=$derived(mode==='domain' || mode==='entity' || (mode==='update' && (target?.kind==='domain' || target?.kind==='entity')))
  let editsAliases=$derived(mode==='entity' || (mode==='update' && target?.kind==='entity'))
  let savedAliases=$derived(aliasesFor(target))
  let aliasesChanged=$derived(savedAliases.length!==aliases.length || savedAliases.some((alias,index)=>alias!==aliases[index]))
  let valueType=$state<AttributeType>('text')
  let schemaId=$state('')
  let parentEntity=$derived(entities.find(entity=>entity.id===parentId))
  let schemas=$derived(sources.filter(source=>source.kind==='schema' && source.parentId===parentEntity?.domain))
  let schema=$derived(schemas.find(source=>source.id===schemaId))
  let fieldType=$derived(schema?.valueType ?? valueType)
  let file=$state<File>()
  let dirty=$derived(mode==='move' || mode==='copy' ? destination!==(target?.parentId ?? '') || (mode==='copy' && name!==target?.name) : mode==='update'
    ? name!==target?.name || value!==(target?.value ?? '') || key!==(target?.key ?? '') || aliasesChanged
    : mode!=='delete' && !!(name || key || aliases.length || domain || parentId || value || file || destination || schemaId || valueType!=='text'))
  const draft=new NativeDraftEditor()
  let draftMode=$derived(mode!=='' && mode!=='import' && mode!=='delete')
  function draftFields():DraftFields{
    return {name,key,aliases:[...aliases],domain,parentId,value,valueType,schemaId,destination}
  }
  $effect(()=>{
    const input=draftFields()
    if(draft.ready && !draft.candidate && draftMode)untrack(()=>draft.capture(input))
  })
  function useDraft(input:DraftFields){
    if(typeof input.name==='string' && !target?.schemaId)name=input.name
    if(typeof input.key==='string')key=input.key
    if(Array.isArray(input.aliases))aliases=[...input.aliases]
    if(typeof input.domain==='string')domain=input.domain
    if(typeof input.parentId==='string')parentId=input.parentId
    if(typeof input.value==='string')value=input.value
    if(typeof input.valueType==='string' && types.includes(input.valueType as AttributeType))valueType=input.valueType as AttributeType
    if(typeof input.schemaId==='string')schemaId=input.schemaId
    if(typeof input.destination==='string')destination=input.destination
  }

  onMount(()=>{
    dialog.showModal()
    closeButton?.focus()
    void refresh()
    function sourcesChanged(){if(!locked && view!=='relationships')void refresh()}
    window.addEventListener('portfolio-sources-changed',sourcesChanged)
    return ()=>{
      live=false
      draft.detach()
      transfer?.controller.abort()
      window.removeEventListener('portfolio-sources-changed',sourcesChanged)
    }
  })

  function explain(err:unknown){
    const failure=sourceFailure(err)
    if(failure.expired)expired()
    return failure.message
  }

  async function refresh(){
    if(locked)return
    pending=true
    error=''
    try{
      const [next,owner]=await Promise.all([readSources(),profileId ? Promise.resolve(profileId) : readProfile().then(profile=>profile.id)])
      if(live){profileId=owner;sources=next;ready=true;importNeedsRefresh=false}
    }catch(err){if(live)error=explain(err)}
    finally{pending=false}
  }

  function label(source:NativeSource){
    return source.alias || source.name
  }
  function aliasesFor(source:QualifiedSource|undefined=undefined){
    return source?.aliases ? [...source.aliases] : source?.alias ? [source.alias] : []
  }
  function sourceLabel(id:string|undefined){
    const source=sources.find(item=>item.id===id)
    return source ? label(source) : 'Unavailable'
  }

  async function begin(next:typeof mode,source:QualifiedSource|undefined=undefined){
    if(locked || !ready || (dirty && !window.confirm('Discard these unsaved source changes?')))return
    if(!draft.clearWritten())return
    draft.detach()
    mode=next;target=source
    name=source?.name ?? '';value=source?.value ?? ''
    key=source?.key ?? '';aliases=aliasesFor(source);valueType=source?.valueType ?? 'text';schemaId=''
    domain='';parentId='';destination=next==='move' || next==='copy' ? source?.parentId ?? '' : '';file=undefined;error='';notice=''
    if(next && next!=='import' && next!=='delete'){
      void draft.begin('source-'+next,source?.id ?? 'root',source?.revision ?? 0,draftFields())
    }
    await tick()
    if(next==='move')destinationSelect?.focus()
    else first?.focus()
  }

  function close(){
    if(locked || recoveryLocked || relationships?.canLeave()===false || (dirty && !window.confirm('Discard these unsaved source changes?')))return
    if(!draft.clearWritten())return
    finish()
  }

  async function openDiscovery(button:HTMLButtonElement,managed=false){
    if(locked || dirty)return
    viewInvoker=button
    view=managed?'managed-search':'discovery'
    await tick()
    discovery?.focusSearch()
  }

  async function openRelationships(source:QualifiedSource,button:HTMLButtonElement){
    if(locked || dirty)return
    viewInvoker=button
    relationshipEntity=source.id
    view='relationships'
    await tick()
    relationships?.focusHeading()
  }

  async function backFromView(){
    if(locked || relationships?.canLeave()===false)return
    if(view==='managed-details'){
      if(detailPath.length){
        managedDetails=detailPath.at(-1)
        detailPath=detailPath.slice(0,-1)
        await tick();detailButton?.focus()
        return
      }
      if(detailBack==='managed-search'){
        view='managed-search'
        await tick();discovery?.focusSearch()
        return
      }
    }
    view='sources'
    await tick()
    if(viewInvoker?.isConnected)viewInvoker.focus()
    else closeButton?.focus()
  }

  async function openManaged(source:QualifiedSource,button:HTMLButtonElement|undefined=undefined){
    if(locked || dirty)return
    if(button)viewInvoker=button
    if(view==='managed-details' && managedDetails)detailPath=[...detailPath,managedDetails]
    else{
      detailPath=[]
      detailBack=view==='managed-search'?'managed-search':'sources'
    }
    managedDetails=source
    view='managed-details'
    locationNotice=''
    await tick();detailButton?.focus()
  }

  async function openLocation(sourceId:string,target:WorkTarget,control:HTMLButtonElement){
    if(locked || view!=='managed-details' || managedDetails?.id!==sourceId || !onManagedLocation || !dialog.open)return
    openingLocation=true
    locationNotice=''
    // Let the Project's own draft prompt receive focus while retaining this inspection.
    dialog.close()
    let opened=false
    try{
      opened=await onManagedLocation(sourceId,target)
    }finally{
      openingLocation=false
      if(live){
        if(opened)finish(false)
        else{
          locationNotice='Location stayed closed. You can refresh references before trying again.'
          await tick()
          if(live && !dialog.open){
            dialog.showModal()
            if(control.isConnected && !control.disabled)control.focus()
            else detailButton?.focus()
          }
        }
      }
    }
  }

  async function discover(source:QualifiedSource){
    view='sources'
    const current=sources.find(item=>item.id===source.id)
    if(!current || current.revision!==source.revision)await refresh()
    const next=sources.find(item=>item.id===source.id)
    if(next)await begin('update',next)
    else if(live)error='This Entity is no longer available.'
  }

  async function openRecovery(){
    if(locked || dirty)return
    showRecovery=true
    await tick()
    sourcesButton?.focus()
  }

  async function backToSources(){
    if(recoveryLocked)return
    showRecovery=false
    await tick()
    recoveryButton?.focus()
  }

  function back(){
    if(view!=='sources'){void backFromView();return}
    if(!showRecovery){close();return}
    if(!recovery?.cancelReview())void backToSources()
  }

  function keyboard(event:KeyboardEvent){
    event.stopPropagation()
    const action=sourceDialogKey(event,isTextEntry(event.target),event.target instanceof HTMLButtonElement,backBinding)
    if(!action)return
    event.preventDefault()
    if(action==='close')back()
  }

  function reviewCurrent(){
    if(!current)return
    if(name===target?.name || current.schemaId)name=current.name
    if(value===(target?.value ?? ''))value=current.value ?? ''
    if(key===(target?.key ?? ''))key=current.key ?? ''
    if(!aliasesChanged)aliases=aliasesFor(current)
    target=current
  }

  async function save(event:SubmitEvent){
    event.preventDefault()
    if(locked || !ready || stale || blockedDelete || !mode || draft.checking || draft.candidate)return
    if(mode!=='import' && !(mode==='attribute' && schema) && !name.trim())return
    if((mode==='entity' || mode==='schema') && !domains.some(item=>item.id===domain))return
    if(mode==='attribute' && (!parentEntity || (schemaId && !schema)))return
    const importing=mode==='import'
    const submitControl=event.submitter instanceof HTMLButtonElement ? event.submitter : undefined
    if(importing && (!file || file.size>mediaFileLimit || importNeedsRefresh))return
    if((mode==='import' || mode==='folder' || mode==='copy') && !validDestination)return
    if(mode==='move' && !moveCommand)return
    pending=true
    error='';notice=''
    const submitted=draftMode?draft.submitting(draftFields()):undefined
    try{
      let command:SourceCommand & {key?:string;aliases?:string[]}
      const identifier=key && key!==target?.key ? {key} : {}
      const displayAliases=aliasesChanged ? {aliases:aliases.map(alias=>alias.trim()).filter(Boolean)} : {}
      if(mode==='domain')command={action:'domain',name,...identifier}
      else if(mode==='schema')command={action:'schema',parentId:domain,name,valueType}
      else if(mode==='entity')command={action:'entity',domain,name,...identifier,...displayAliases}
      else if(mode==='attribute')command=schema
        ? {action:'attribute',parentId,name:schema.name,value,schemaId:schema.id}
        : {action:'attribute',parentId,name,value,valueType}
      else if(mode==='folder')command={action:'folder',name,parentId:destination}
      else if(mode==='move' && moveCommand)command=moveCommand
      else if(mode==='update' && target)command={action:'update',id:target.id,revision:target.revision,name,
        ...identifier,...displayAliases,...(target.kind==='attribute'?{value}:{})}
      else if(mode==='delete' && target)command={action:'delete',id:target.id,revision:target.revision,confirm:true}
      else if(mode==='import' && file){await importManaged(file);return}
      else if(mode==='copy' && target){
        const copied=await copyManagedFile(target.id,target.revision,destination,name)
        if(submitted)draft.clearWritten(submitted)
        if(!live)return
        draft.detach()
        sources=[...sources,copied]
        mode='';target=undefined;name='';destination=''
        notice='File copied.'
        window.dispatchEvent(new Event('portfolio-sources-changed'))
        closeButton?.focus()
        return
      }
      else return
      if(!live)return
      const next=await changeSource(command)
      if(submitted)draft.clearWritten(submitted)
      if(!live)return
      draft.detach()
      sources=next
      mode='';target=undefined;name='';key='';aliases=[];domain='';parentId='';destination='';value='';schemaId='';valueType='text';file=undefined
      notice='Sources updated.'
      window.dispatchEvent(new Event('portfolio-sources-changed'))
      closeButton?.focus()
    }catch(err){
      if(!live)return
      error=explain(err)
      if(sourceFailure(err).reload){
        if(mode==='domain' || mode==='entity')error='That key is in use. Choose a distinct key.'
        try{
          const next=await readSources()
          if(live)sources=next
        }catch(reloadError){if(live)error=explain(reloadError)}
      }
    }finally{
      pending=false
      if(live && importing && mode==='import'){
        await tick()
        submitControl?.focus({preventScroll:true})
      }
    }
  }
  async function importManaged(selected:File){
    const controller=new AbortController()
    transfer={action:'Importing file',controller}
    try{
      const record=await mediaV1.importFile(selected,destination,controller.signal)
      if(!live)return
      sources=[...sources.filter(source=>source.id!==record.id),record]
      mode='';file=undefined;destination=''
      notice='File imported.'
      window.dispatchEvent(new Event('portfolio-sources-changed'))
      closeButton?.focus()
      transfer=undefined
      try{
        const next=await readSources()
        if(live)sources=next
      }catch(refreshError){
        if(live)error=explain(refreshError)
      }
    }catch(err){
      if(!live)return
      if(!controller.signal.aborted)throw err
      importNeedsRefresh=true
      notice='Transfer stopped. Check the file list before trying again.'
      try{
        const next=await readSources()
        if(live){sources=next;importNeedsRefresh=false;window.dispatchEvent(new Event('portfolio-sources-changed'))}
      }catch(refreshError){
        if(live)error=explain(refreshError)
      }
    }finally{transfer=undefined}
  }
  async function download(source:NativeSource,invoker:HTMLButtonElement){
    if(locked)return
    const controller=new AbortController()
    transfer={action:'Downloading file',controller}
    pending=true
    error=''
    try{
      const blob=await mediaV1.download(source.id,controller.signal)
      if(!live || controller.signal.aborted)return
      const url=URL.createObjectURL(blob)
      const link=document.createElement('a')
      link.href=url
      link.download=sourceDownloadName(source.name)
      document.body.append(link)
      try{link.click()}
      finally{link.remove();setTimeout(()=>URL.revokeObjectURL(url),1000)}
    }catch(err){if(live && !controller.signal.aborted)error=explain(err)}
    finally{
      if(live && controller.signal.aborted)notice='Download stopped.'
      pending=false;transfer=undefined
      await tick()
      if(live && invoker.isConnected)invoker.focus({preventScroll:true})
    }
  }
</script>

<dialog class="source-manager" aria-labelledby="source-manager-title" bind:this={dialog}
  onkeydown={keyboard} oncancel={event=>{event.preventDefault();back()}}>
  <h2 id="source-manager-title">Data Management</h2>
  <button bind:this={closeButton} aria-disabled={locked || recoveryLocked} onclick={close}>Close</button>
  {#if showRecovery}
    <button bind:this={sourcesButton} aria-disabled={recoveryLocked} onclick={backToSources}>Back to sources</button>
    <RecoveryPanel bind:this={recovery} {busy} {expired} {canRestore} {prepareRecovery} {onSessionEnding}/>
  {:else if view==='relationships'}
    <button onclick={backFromView}>Back to sources</button>
    <EntityRelationships bind:this={relationships} {profileId} entityId={relationshipEntity} {sources}
      disabled={busy} {expired} search={searchSources} list={listSourceRelationships}
      change={changeSourceRelationship} refreshSources={refresh}/>
  {:else if view==='discovery' || view==='managed-search'}
    <button onclick={backFromView}>Back to sources</button>
    <QualifiedSourcePicker bind:this={discovery} {profileId} {expired} {domains} disabled={locked}
      label={view==='managed-search'?'Find managed content':'Find an Entity to edit'}
      managedSearch={view==='managed-search'?searchSources:undefined}
      managedPath={source=>managed.pathLabel(source.parentId ?? '')}
      search={searchSources} onSelect={view==='managed-search'?openManaged:discover}/>
  {:else if view==='managed-details' && managedDetails}
    <button bind:this={detailButton} onclick={backFromView}>Back</button>
    {#if locationNotice}<p role="status">{locationNotice}</p>{/if}
    {#key managedDetails.id}
      <ManagedSourceDetails source={managedDetails} {sources} {expired} inspect onSelect={openManaged}
        onOpenLocation={onManagedLocation?openLocation:undefined} {openingLocation}/>
    {/key}
  {:else}
  <button bind:this={recoveryButton} disabled={locked || dirty} onclick={openRecovery}>Backup and recovery…</button>
  {#if dirty}<p>Save or cancel the source changes to open backup and recovery.</p>{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if transfer}
    <p role="status">{transfer.action}…</p>
    <button onclick={()=>transfer?.controller.abort()}>Stop transfer</button>
  {/if}
  {#if !ready}
    {#if pending}<p role="status">Loading sources…</p>
    {:else}<button disabled={locked} onclick={refresh}>Retry load</button>{/if}
  {:else}
    <div class="actions">
      <button disabled={locked} onclick={()=>begin('domain')}>New domain</button>
      <button disabled={locked || !domains.length} onclick={()=>begin('schema')}>New attribute definition</button>
      <button disabled={locked || !domains.length} onclick={()=>begin('entity')}>New Entity</button>
      <button disabled={locked || dirty} onclick={event=>openDiscovery(event.currentTarget)}>Find Entity…</button>
      <button disabled={locked || dirty} onclick={event=>openDiscovery(event.currentTarget,true)}>Search managed content…</button>
      <button disabled={locked || !entities.length} onclick={()=>begin('attribute')}>New attribute</button>
      <button disabled={locked} onclick={()=>begin('folder')}>New folder</button>
      <button disabled={locked} onclick={()=>begin('import')}>Import file</button>
      <button disabled={locked} onclick={refresh}>Refresh sources</button>
    </div>
    {#if mode}
      <form onsubmit={save}>
        {#if stale}
          {#if current}
            <p role="status">Current name: {current.name}{current.key ? ' · Key: '+current.key : ''}{aliasesFor(current).length ? ' · Aliases: '+aliasesFor(current).join(', ') : ''}{current.kind==='attribute' ? ' · Value: '+(current.value ?? '') : ''}</p>
            <button type="button" disabled={locked} onclick={reviewCurrent}>Use current revision</button>
          {:else}
            <p role="status">This source is unavailable. Copy any unsaved text before closing.</p>
          {/if}
        {/if}
        {#if mode==='delete'}
          <p>Delete “{target?.name}”?</p>
          {#if blockedDelete}<p role="status">Empty this folder before deleting it.</p>{/if}
          {#if target?.kind==='entity'}<p>Its attributes will also be deleted. Existing references will show as missing.</p>
          {:else if target?.kind==='attribute'}<p>Existing references to this attribute will show as missing.</p>{/if}
          <button bind:this={first} type="button" disabled={locked} onclick={()=>begin('')}>Cancel</button>
        {:else if mode==='move'}
          <p>Move “{target?.name}” from {managed.pathLabel(target?.parentId ?? '')}.</p>
        {:else if mode==='import'}
          <label>File (up to 16 MiB)
            <input bind:this={first} type="file" required disabled={locked} onchange={event=>file=event.currentTarget.files?.[0]}/>
          </label>
          {#if file && file.size>mediaFileLimit}<p role="alert">Choose a file no larger than 16 MiB.</p>{/if}
        {:else}
          {#if !(mode==='attribute' && schema)}
            <label>Name <input bind:this={first} required bind:value={name} readonly={locked || !!target?.schemaId}/></label>
          {/if}
          {#if editsKey}
            <label>{mode==='domain' || target?.kind==='domain' ? 'Domain key' : 'Object key'}
              <input bind:value={key} maxlength="64" pattern="[a-z0-9_]{1,64}" required={!!target?.key} readonly={locked}/>
            </label>
            {#if !target?.key}<small>Leave blank to derive the key from the name.</small>{/if}
            <small>Use lowercase letters, digits and underscores.</small>
          {/if}
          {#if editsAliases}
            <fieldset>
              <legend>Aliases</legend>
              {#each aliases as _, index}
                <label>Alias {index+1} <input bind:value={aliases[index]} readonly={locked}/></label>
                <button type="button" disabled={locked} onclick={()=>aliases.splice(index,1)}>Remove alias {index+1}</button>
              {/each}
              <button type="button" disabled={locked || aliases.length>=32} onclick={()=>aliases.push('')}>Add alias</button>
            </fieldset>
          {/if}
          {#if mode==='entity' || mode==='schema'}
            <label>Domain
              <select bind:value={domain} required disabled={locked}>
                <option value="">Choose a domain</option>
                {#each domains as item (item.id)}<option value={item.id}>{item.name}{item.key ? ' · '+item.key : ''}</option>{/each}
              </select>
            </label>
          {/if}
          {#if mode==='attribute'}
            <label>Entity
              <select bind:value={parentId} onchange={()=>{schemaId='';value=''}} required disabled={locked}>
                <option value="">Choose an Entity</option>
                {#each entities as entity (entity.id)}<option value={entity.id}>{entity.qualifiedId ?? sourceLabel(entity.domain)} · {label(entity)}</option>{/each}
              </select>
            </label>
            {#if schemas.length}
              <label>Attribute definition
                <select bind:value={schemaId} onchange={()=>value=''} disabled={locked}>
                  <option value="">Custom attribute</option>
                  {#each schemas as definition (definition.id)}<option value={definition.id}>{definition.name}</option>{/each}
                </select>
              </label>
            {/if}
          {/if}
          {#if mode==='schema' || (mode==='attribute' && !schema)}
            <label>Value type
              <select bind:value={valueType} onchange={()=>value=''} disabled={locked}>
                {#each types as type}<option value={type}>{type}</option>{/each}
              </select>
            </label>
          {/if}
          {#if mode==='attribute' || target?.kind==='attribute'}
            <label>Value ({fieldType})
              {#if fieldType==='text'}
                <textarea bind:value={value} readonly={locked}></textarea>
              {:else if fieldType==='boolean'}
                <select bind:value={value} required disabled={locked}>
                  <option value="">Choose a value</option><option value="true">True</option><option value="false">False</option>
                </select>
              {:else}
                <input type={fieldType==='date'?'date':'text'} inputmode={fieldType==='integer'?'numeric':fieldType==='decimal'?'decimal':undefined}
                  required bind:value={value} readonly={locked}/>
              {/if}
            </label>
          {/if}
        {/if}
        {#if mode==='import' || mode==='folder' || mode==='move' || mode==='copy'}
          <label>Destination folder
            <select bind:this={destinationSelect} bind:value={destination} disabled={locked}>
              <option value="">Managed files</option>
              {#if !validDestination}<option value={destination} disabled>Destination unavailable</option>{/if}
              {#each locations as folder (folder.id)}
                <option value={folder.id}>{folder.label}</option>
              {/each}
            </select>
          </label>
        {/if}
        {#if draftMode}
          <NativeDraftControls {draft} revision={current?.revision ?? 0} busy={locked} targetAvailable={!stale} apply={useDraft}/>
        {/if}
        <button class="primary" disabled={locked || stale || blockedDelete || draft.checking || !!draft.candidate || (mode==='import' && (!file || file.size>mediaFileLimit || !validDestination || importNeedsRefresh)) || ((mode==='folder' || mode==='copy') && !validDestination) || (mode==='move' && !moveCommand)}>
          {mode==='delete'?'Confirm deletion':mode==='import'?'Import file':mode==='move'?'Move':mode==='copy'?'Copy file':mode==='folder'?'Create folder':'Save source'}
        </button>
        {#if mode!=='delete'}<button type="button" disabled={locked} onclick={()=>begin('')}>Cancel</button>{/if}
      </form>
    {/if}
    <ul aria-label="Sources">
      {#each sources as source (source.id)}
        <li>
          <div><strong>{label(source)}</strong>
            {#if source.kind==='entity'}
              <small>Entity · {source.qualifiedId ?? sourceLabel(source.domain)}{source.alias ? ' · '+source.name : ''}</small>
              {#if aliasesFor(source).length}<small>{aliasesFor(source).join(', ')}</small>{/if}
            {:else if source.kind==='attribute'}<small>{source.valueType} attribute · {sourceLabel(source.parentId)}</small>
            {:else if source.kind==='schema'}<small>{source.valueType} definition · {sourceLabel(source.parentId)}</small>
            {:else if source.kind==='file'}<small>Managed file · {source.size ?? 0} bytes · {managed.pathLabel(source.parentId ?? '')}</small>
            {:else if source.kind==='folder'}<small>Folder · {managed.pathLabel(source.id)}</small>
            {:else}<small>Domain{source.key ? ' · '+source.key : ''}</small>{/if}
          </div>
          {#if source.kind==='file'}
            <button aria-label={'Download '+source.name} disabled={locked} onclick={event=>download(source,event.currentTarget)}>Download</button>
            <button aria-label={'Copy '+source.name} disabled={locked} onclick={()=>begin('copy',source)}>Copy…</button>
          {/if}
          {#if source.kind==='entity'}
            <button disabled={locked || dirty} aria-label={'Relationships for '+(source.qualifiedId ?? source.name)}
              onclick={event=>openRelationships(source,event.currentTarget)}>Relationships…</button>
          {/if}
          {#if source.kind==='file' || source.kind==='folder'}
            <button aria-label={'Inspect '+source.name} disabled={locked || dirty} onclick={event=>openManaged(source,event.currentTarget)}>Inspect…</button>
            <button aria-label={'Move '+source.name} disabled={locked} onclick={()=>begin('move',source)}>Move…</button>
          {/if}
          <button aria-label={'Edit '+source.name} disabled={locked} onclick={()=>begin('update',source)}>Edit</button>
          <button aria-label={'Delete '+source.name} disabled={locked || (source.kind==='folder' && managed.nonempty(source.id))} onclick={()=>begin('delete',source)}>Delete…</button>
        </li>
      {/each}
    </ul>
    {#if !sources.length}<p>No sources yet.</p>{/if}
  {/if}
  {/if}
</dialog>

<style>
  .source-manager {width:min(38rem,calc(100% - 2rem));max-height:calc(100% - 2rem);padding:1rem;border:1px solid var(--line);border-radius:.45rem;background:var(--paper);color:inherit;overflow:auto}
  .source-manager::backdrop {background:#24363135}
  h2 {margin-bottom:.6rem}
  .actions,li {display:flex;align-items:center;flex-wrap:wrap;gap:.45rem}
  .actions,form {margin-top:.75rem}
  input,select,textarea {display:block;width:100%;font:inherit}
  :is(select,textarea) {padding:.35rem;color:inherit;background:var(--paper);border:1px solid var(--line);border-radius:.35rem}
  ul {list-style:none;padding:0}
  li {padding:.5rem 0;border-top:1px solid var(--line)}
  li div {flex:1 1 10rem;min-width:0;overflow-wrap:anywhere}
  li small {display:block}
</style>
