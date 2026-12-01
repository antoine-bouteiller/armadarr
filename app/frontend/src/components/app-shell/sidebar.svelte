<script lang="ts">
  import type { Snippet } from 'svelte'

  import { isCurrentPath } from '@/components/navigation/current-path'
  import { navGroups } from '@/components/navigation/nav-items'
  import { isVisibleOn, startLink } from '@/components/navigation/surface-routes'
  import type { Surface } from '@/gen/armadarr/v1/session_pb'

  const { currentPath, footer, surface }: { currentPath: string; footer: Snippet; surface: Surface } = $props()

  const groups = $derived(
    navGroups
      .map((group) => ({ ...group, items: group.items.filter((item) => isVisibleOn(surface, item.href)) }))
      .filter((group) => group.items.length > 0)
  )
</script>

<aside class="sidebar">
  <a class="brand" href={startLink(surface).href}>
    <img alt="" height="28" src="/icon.svg" width="28" />
    <span class="label">Armadarr</span>
  </a>
  <nav aria-label="Main" class="nav">
    {#each groups as group, index (index)}
      <div class="group">
        {#if group.label}<p class="group-label">{group.label}</p>{/if}
        {#each group.items as item (item.href)}
          <a aria-current={isCurrentPath(currentPath, item.href) ? 'page' : undefined} class="item" href={item.href} title={item.label}>
            <item.icon />
            <span class="label">{item.label}</span>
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
    .item {
      justify-content: center;
      padding: 0;
    }

    .group-label {
      display: none;
    }

    .label {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  }
</style>
