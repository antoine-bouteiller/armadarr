<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import type { Snippet } from 'svelte'
  import { MediaQuery } from 'svelte/reactivity'

  import { isVisibleOn } from '@/components/navigation/surface-routes'
  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import type { HealthService } from '@/gen/armadarr/v1/health_pb'
  import type { Surface } from '@/gen/armadarr/v1/session_pb'

  import NotFound from './not-found.svelte'
  import ServerStatus from './server-status.svelte'
  import Sidebar from './sidebar.svelte'
  import TabBar from './tab-bar.svelte'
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
  const check = $derived(health.check({}))
  const narrow = new MediaQuery('(max-width: 860px)')
</script>

<svelte:head>
  {#if !visible}<title>Not found · Armadarr</title>{/if}
</svelte:head>
<a class="skip" href="#content">Skip to content</a>
<div class="app">
  <Sidebar {currentPath} {surface}>
    {#snippet footer()}
      <ThemeSwitcher />
      <ServerStatus {check} />
    {/snippet}
  </Sidebar>
  <div class="main">
    <Topbar {surface} />
    <main class="content" id="content" tabindex="-1">
      {#if visible}
        {@render children()}
      {:else}
        <NotFound pathname={currentPath} {surface} />
      {/if}
    </main>
  </div>
  {#if narrow.current}<TabBar {check} {currentPath} {surface} />{/if}
</div>
<Toaster />

<style>
  :global(:root):has(.app) {
    --shell-sidebar-width: var(--sidebar);
    --shell-top-inset: var(--topbar);
    --shell-bottom-inset: 0px;
  }

  .app {
    display: grid;
    grid-template-columns: var(--shell-sidebar-width) minmax(0, 1fr);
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
    :global(:root):has(.app) {
      --shell-sidebar-width: 0px;
      --shell-bottom-inset: calc(var(--tabbar) + env(safe-area-inset-bottom));
    }

    .app {
      display: block;
    }

    .content {
      padding-block: var(--s-6) calc(var(--shell-bottom-inset) + var(--s-12));
    }
  }
</style>
