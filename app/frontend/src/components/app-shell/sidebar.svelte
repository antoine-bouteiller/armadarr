<script lang="ts">
  import type { Snippet } from 'svelte'

  import { isCurrentPath } from '@/components/navigation/current-path'
  import { startLink, visibleNavGroups } from '@/components/navigation/surface-routes'
  import type { Surface } from '@/gen/armadarr/v1/session_pb'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    counts: Readonly<Record<string, number | undefined>>
    currentPath: string
    footer: Snippet
    surface: Surface
  }

  const { counts, currentPath, footer, surface }: Props = $props()

  const groups = $derived(visibleNavGroups(surface))
</script>

<aside class="sidebar">
  <a class="brand" href={startLink(surface).href}>
    <img alt="" height="28" src="/icon.svg" width="28" />
    <span>Armadarr</span>
  </a>
  <nav aria-label={m.nav_main()} class="nav">
    {#each groups as group, index (index)}
      <div class="group">
        {#if group.label}<p class="group-label">{group.label}</p>{/if}
        {#each group.items as item (item.href)}
          {@const count = counts[item.href]}
          <a aria-current={isCurrentPath(currentPath, item.href) ? 'page' : undefined} class="item" href={item.href} title={item.label}>
            <item.icon />
            <span>{item.label}</span>
            {#if count}<b class="count">{count}</b>{/if}
          </a>
        {/each}
      </div>
    {/each}
  </nav>
  <div class="footer">{@render footer()}</div>
</aside>

<style>
  .sidebar {
    position: sticky;
    top: 0;
    display: flex;
    flex-direction: column;
    height: 100dvh;
    padding: var(--s-4) var(--s-3);
    border-right: 1px solid var(--line);
    background: var(--sidebar-bg);
  }

  .brand {
    display: flex;
    align-items: center;
    gap: var(--s-3);
    padding: var(--s-1) var(--s-2) var(--s-6);
    font: var(--t-title3);
    letter-spacing: var(--t-title3-track);
  }

  .brand img {
    border-radius: 7px;
  }

  .nav {
    flex: 1;
    overflow-y: auto;
  }

  .group + .group {
    margin-top: var(--s-6);
  }

  .group-label {
    padding: 0 var(--s-3) var(--s-2);
    color: var(--text-faint);
    font: var(--t-footnote);
  }

  .item {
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

  .count {
    display: grid;
    place-items: center;
    min-width: 20px;
    height: 20px;
    margin-left: auto;
    padding: 0 6px;
    border-radius: var(--r-pill);
    background: var(--surface-3);
    color: var(--text-muted);
    font: var(--t-caption);
  }

  .item + .item {
    margin-top: 2px;
  }

  .item:hover {
    background: var(--surface-3);
    color: var(--text);
  }

  .item[aria-current='page'] {
    background: var(--surface-1);
    color: var(--text);
    box-shadow: var(--shadow-card);
  }

  .item[aria-current='page'] :global(svg) {
    color: var(--accent-text);
  }

  .footer {
    display: grid;
    gap: var(--s-3);
    padding-top: var(--s-3);
    border-top: 1px solid var(--line);
  }

  @media (max-width: 860px) {
    .sidebar {
      display: none;
    }
  }
</style>
