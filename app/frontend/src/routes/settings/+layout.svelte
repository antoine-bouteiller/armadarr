<script lang="ts">
  import { page } from '$app/state'
  import type { Component, Snippet } from 'svelte'

  import { isCurrentPath } from '@/components/navigation/current-path'
  import Captions from '@/components/ui/data-display/icons/captions.svelte'
  import Clock from '@/components/ui/data-display/icons/clock.svelte'
  import Film from '@/components/ui/data-display/icons/film.svelte'
  import type { IconProps } from '@/components/ui/data-display/icons/icon-types'
  import Monitor from '@/components/ui/data-display/icons/monitor.svelte'
  import Radar from '@/components/ui/data-display/icons/radar.svelte'
  import Sliders from '@/components/ui/data-display/icons/sliders.svelte'
  import Tv from '@/components/ui/data-display/icons/tv.svelte'
  import User from '@/components/ui/data-display/icons/user.svelte'
  import PageHeader from '@/components/ui/layout/page-header/page-header.svelte'
  import { m } from '@/lib/paraglide/messages'

  import { settingsAreas } from './areas'

  // Kept out of areas.ts, which the index route's load reads, so that file stays plain data.
  const icons = new Map<string, Component<IconProps>>([
    ['/settings/download-clients', Monitor],
    ['/settings/indexers', Radar],
    ['/settings/profiles', Sliders],
    ['/settings/library', Film],
    ['/settings/subtitles', Captions],
    ['/settings/plex', Tv],
    ['/settings/tasks', Clock],
    ['/settings/users', User],
  ])

  const { children }: { children: Snippet } = $props()
</script>

<div class="head"><PageHeader title={m.nav_settings()} /></div>
<div class="settings">
  <nav aria-label={m.nav_settings()} class="menu">
    {#each settingsAreas as area (area.href)}
      {@const Icon = icons.get(area.href)}
      <a aria-current={isCurrentPath(page.url.pathname, area.href) ? 'page' : undefined} href={area.href}>
        {#if Icon}<Icon size="sm" />{/if}
        {area.label}
      </a>
    {/each}
  </nav>
  <div class="area">{@render children()}</div>
</div>

<style>
  .head {
    margin-bottom: var(--s-6);
  }

  .settings {
    display: grid;
    grid-template-columns: 200px minmax(0, 1fr);
    gap: var(--s-6);
    align-items: start;
  }

  .menu {
    position: sticky;
    top: calc(var(--shell-top-inset, 0px) + var(--s-6));
    display: grid;
    gap: 2px;
  }

  .menu a {
    display: flex;
    align-items: center;
    gap: var(--s-3);
    height: 34px;
    padding: 0 var(--s-3);
    border-radius: var(--r-btn);
    color: var(--text-muted);
    font: var(--t-subhead);
    transition:
      background-color var(--dur-fast),
      color var(--dur-fast);
  }

  .menu a:hover {
    background: var(--surface-2);
    color: var(--text);
  }

  .menu a[aria-current='page'] {
    background: var(--surface-1);
    color: var(--text);
    box-shadow: var(--shadow-card);
  }

  .menu a[aria-current='page'] :global(svg) {
    color: var(--accent-text);
  }

  .area {
    min-width: 0;
  }

  @media (max-width: 860px) {
    .settings {
      grid-template-columns: minmax(0, 1fr);
    }

    .menu {
      position: static;
      display: flex;
      flex-wrap: nowrap;
      /* Room for the current link's shadow, which the scroll container would otherwise clip. */
      margin: calc(-1 * var(--s-1));
      padding: var(--s-1);
      overflow-x: auto;
      scrollbar-width: none;
    }

    .menu a {
      flex: none;
      white-space: nowrap;
    }
  }
</style>
