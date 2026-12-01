<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import type { Snippet } from 'svelte'

  import { isVisibleOn } from '@/components/navigation/surface-routes'
  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import type { HealthService } from '@/gen/armadarr/v1/health_pb'
  import type { Surface } from '@/gen/armadarr/v1/session_pb'

  import NotFound from './not-found.svelte'
  import ServerStatus from './server-status.svelte'
  import Sidebar from './sidebar.svelte'
  import ThemeSwitcher from './theme-switcher.svelte'
  import Topbar from './topbar.svelte'

  interface Props {
    children: Snippet
    currentPath: string
    health: Client<typeof HealthService>
    surface: Surface
  }

  const { children, currentPath, health, surface }: Props = $props()

  const visible = $derived(isVisibleOn(surface, currentPath))
</script>

<svelte:head>
  {#if !visible}<title>Not found · Armadarr</title>{/if}
</svelte:head>
<a class="skip" href="#content">Skip to content</a>
<div class="app">
  <Sidebar {currentPath} {surface}>
    {#snippet footer()}
      <div class="theme"><ThemeSwitcher /></div>
      <ServerStatus {health} />
    {/snippet}
  </Sidebar>
  <div class="main">
    <Topbar />
    <main class="content" id="content" tabindex="-1">
      {#if visible}
        {@render children()}
      {:else}
        <NotFound pathname={currentPath} {surface} />
      {/if}
    </main>
  </div>
</div>
<Toaster />

<style>
  .app {
    /* ActionBar centres itself on the content area with this offset. */
    --shell-sidebar-width: var(--sidebar);
    display: grid;
    grid-template-columns: var(--sidebar) 1fr;
    min-height: 100dvh;
  }

  .main {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .content {
    width: 100%;
    max-width: 1480px;
    padding: var(--s-8) var(--gutter) 64px;
    outline: none;
  }

  .skip {
    position: absolute;
    top: -60px;
    left: var(--s-4);
    z-index: var(--z-toast);
    padding: var(--s-2) var(--s-4);
    border-radius: var(--r-btn);
    background: var(--accent);
    color: var(--accent-ink);
    font: var(--t-subhead);
  }

  .skip:focus {
    top: var(--s-3);
  }

  @media (max-width: 860px) {
    .app {
      --shell-sidebar-width: var(--rail);
      grid-template-columns: var(--rail) 1fr;
    }

    .theme {
      display: none;
    }
  }
</style>
