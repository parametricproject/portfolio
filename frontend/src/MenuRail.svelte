<script lang="ts">
  import { entryIcons, type Entry } from './navigation'

  let {axis, label, items, index, pick,idle=false,activity}: {
    axis: 'categories' | 'options'
    label: string
    items: Entry[]
    index: number
    idle?:boolean
    activity?:()=>void
    pick: (index: number) => void
  } = $props()

  const categoryIcons:Record<string,string>={
    Profile:'M8 8a4 4 0 1 0 8 0 4 4 0 1 0-8 0 M4 21c0-8 16-8 16 0',
    Settings:'M3 7h7m5 0h6M3 17h12m4 0h2 M10 4v6h5V4z M15 14v6h4v-6z',
    Reminders:'M4 17h16l-2-3V10a6 6 0 0 0-12 0v4z M10 20q2 3 4 0',
    Notes:'M4 4h16v11l-5 5H4z M15 20v-5h5',
    Projects:entryIcons.project,
    Skills:'m2 9 10-5 10 5-10 5z M6 12v5q6 5 12 0v-5',
    Interests:'M6 3h12v18l-6-4-6 4z'
  }
  const optionIcons:Record<string,string>={
    'Display name':categoryIcons.Profile,
    'Session':'M12 3 20 6v5q0 6-8 10-8-4-8-10V6z M9 12l2 2 4-4',
    'Manage profiles':'M3 4h18v16H3z M8 10a2 2 0 1 0 0-4 2 2 0 0 0 0 4 M5 17c0-4 6-4 6 0 M14 9h4m-4 4h4m-4 4h4',
    'Keyboard':'M2 6h20v12H2z M5 10h.1 M9 10h.1 M13 10h.1 M17 10h.1 M5 14h.1 M9 14h8',
    'Storage':'M4 6a8 3 0 1 0 16 0 8 3 0 1 0-16 0 M4 6v12a8 3 0 0 0 16 0V6 M4 12a8 3 0 0 0 16 0',
    'Overlay':'M3 4h18v16H3z M3 15h18 M7 17.5h.1m5 0h.1m5 0h.1',
    'Notifications':categoryIcons.Reminders,
    'Application information':'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18 M12 11v5m0-8h.1',
    'Retained drafts':'M6 3h9l3 3v15H6z M9 9h6m-6 4h6m-6 4h4',
    'Authentication':'M5 10h14v11H5z M8 10V7a4 4 0 0 1 8 0v3 M12 14v3',
    'Connectivity':'M3 9c4-4 14-4 18 0m-15 4c3-3 9-3 12 0m-9 3c2-1 4-1 6 0m-3 3h.1',
    'Diagnostics':'M3 17h4l3-10 4 13 3-7h4 M3 3h18v18H3z',
    'Upcoming':'M4 5h16v15H4z M4 9h16 M8 3v4m8-4v4 M9 14h6',
    'Unscheduled':'M4 5h16v15H4z M4 9h16 M8 3v4m8-4v4',
    'Completed':'M4 5h16v15H4z M4 9h16 M8 3v4m8-4v4 M8 14l3 3 5-5',
  }
</script>

{#snippet tile(item:Entry)}
    <svg class="entry-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">
      {#if axis==='categories' && categoryIcons[item.label]}
        <path d={categoryIcons[item.label]}/>
      {:else}
        <path d={item.icon?entryIcons[item.icon]:!item.id && optionIcons[item.label] || entryIcons[item.children?'directory':'text']}/>
      {/if}
    </svg><span class="tile-label">{item.label}</span>
{/snippet}

<nav class={'rail '+axis} class:idle={axis==='options' && idle} onfocusin={activity} aria-label={label}>
  {#each items as item,i (item.id ?? item)}
    <button class="tile" class:above={i<index} class:surrounding={i!==index} style:--offset={i-index} aria-current={i===index?'true':undefined}
      aria-label={item.icon ? item.label+', '+(item.icon==='url'?'link':item.icon) : undefined}
      title={item.label}
      tabindex={i===index?0:-1} onclick={()=>pick(i)}>{@render tile(item)}</button>
  {/each}
  {#if items.length}
    <!-- The fixed frame clips a second, high-contrast rendering of the moving
         labels. Only the underlying native buttons receive input or focus. -->
    <div class="selection-frame" aria-hidden="true">
      {#each items as item,i (item.id ?? item)}
        <span class="tile" class:above={i<index} class:surrounding={i!==index} style:--offset={i-index}>{@render tile(item)}</span>
      {/each}
    </div>
  {/if}
</nav>
