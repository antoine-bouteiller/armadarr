<script lang="ts">
  import { isCurrentPath } from '@/components/navigation/current-path'
  import { tabBarItems } from '@/components/navigation/surface-routes'
  import Menu from '@/components/ui/data-display/icons/menu.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type { CheckResponse } from '@/gen/armadarr/v1/health_pb'
  import type { Surface } from '@/gen/armadarr/v1/session_pb'

  import ServerStatus from './server-status.svelte'
  import ThemeSwitcher from './theme-switcher.svelte'

  interface Props {
    check: Promise<CheckResponse>
    currentPath: string
    surface: Surface
  }

  const { check, currentPath, surface }: Props = $props()

  const { more: moreItems, tabs } = $derived(tabBarItems(surface))
  const moreCurrent = $derived(moreItems.some((item) => isCurrentPath(currentPath, item.href)))

  let open = $state(false)
</script>

<nav aria-label="Main" class="tabbar">
  {#each tabs as item (item.href)}
    <a aria-current={isCurrentPath(currentPath, item.href) ? 'page' : undefined} class="tab" href={item.href}>
      <item.icon />
      {item.label}
    </a>
  {/each}
  <button
    aria-current={moreCurrent ? 'page' : undefined}
    aria-expanded={open}
    aria-haspopup="dialog"
    class="tab"
    onclick={() => (open = true)}
    type="button"
  >
    <Menu />
    More
  </button>
</nav>

<Dialog bind:open title="More">
  {#if moreItems.length > 0}
    <nav aria-label="More" class="more-nav">
      {#each moreItems as item (item.href)}
        <a aria-current={isCurrentPath(currentPath, item.href) ? 'page' : undefined} href={item.href} onclick={() => (open = false)}>
          <item.icon />
          {item.label}
        </a>
      {/each}
    </nav>
  {/if}
  <div class="more-footer">
    <ThemeSwitcher iconOnly={false} />
    <ServerStatus {check} />
  </div>
</Dialog>

<style>
  .tabbar {
    position: fixed;
    inset: auto 0 0;
    z-index: var(--z-topbar);
    display: grid;
    grid-auto-flow: column;
    grid-auto-columns: minmax(0, 1fr);
    height: var(--shell-bottom-inset);
    padding-bottom: env(safe-area-inset-bottom);
    border-top: 1px solid var(--line);
    background: color-mix(in oklab, var(--bg) 85%, transparent);
    backdrop-filter: blur(14px) saturate(140%);
  }

  .tab {
    display: grid;
    align-content: center;
    justify-items: center;
    gap: 3px;
    color: var(--text-muted);
    font: var(--t-caption);
    transition: color var(--dur-fast);
  }

  .tab:hover,
  .tab[aria-current='page'] {
    color: var(--accent-text);
  }

  .more-nav a {
    display: flex;
    align-items: center;
    gap: var(--s-3);
    height: 44px;
    padding: 0 var(--s-3);
    border-radius: var(--r-btn);
    color: var(--text-muted);
    font: var(--t-subhead);
  }

  .more-nav a:hover,
  .more-nav a[aria-current='page'] {
    background: var(--surface-2);
    color: var(--text);
  }

  .more-nav a[aria-current='page'] :global(svg) {
    color: var(--accent-text);
  }

  .more-footer {
    display: grid;
    gap: var(--s-3);
  }

  .more-nav + .more-footer {
    padding-top: var(--s-4);
    border-top: 1px solid var(--line);
  }
</style>
