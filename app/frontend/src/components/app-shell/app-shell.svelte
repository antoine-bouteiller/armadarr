<script lang="ts">
  import { afterNavigate, beforeNavigate } from '$app/navigation'
  import { page } from '$app/state'
  import type { Client } from '@connectrpc/connect'
  import { tick } from 'svelte'
  import type { Snippet } from 'svelte'
  import { MediaQuery } from 'svelte/reactivity'

  import { isVisibleOn, searchPath } from '@/components/navigation/surface-routes'
  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import type { RequestService } from '@/gen/armadarr/v1/requests_pb'
  import type { Surface } from '@/gen/armadarr/v1/session_pb'
  import { m } from '@/lib/paraglide/messages'

  import NotFound from './not-found.svelte'
  import Sidebar from './sidebar.svelte'
  import TabBar from './tab-bar.svelte'
  import ThemeSwitcher from './theme-switcher.svelte'
  import Topbar from './topbar.svelte'

  interface Props {
    children: Snippet
    /** A number shown on the navigation entry of each href, left out while it is zero or unknown. */
    counts?: Readonly<Record<string, number | undefined>>
    currentPath: string
    localePicker?: Snippet
    /** What the top bar's search reads. */
    search?: Client<typeof RequestService>
    surface: Surface
  }

  const { children, counts = {}, currentPath, localePicker, search, surface }: Props = $props()

  const visible = $derived(isVisibleOn(surface, currentPath))
  // The search page is the whole screen: it has its own field, and the bars give way to it.
  const fullscreen = $derived(visible && currentPath === searchPath)
  const narrow = new MediaQuery('(max-width: 860px)')
  let topbar: ReturnType<typeof Topbar> | undefined = $state()
  let restoreSearchFocus = false

  beforeNavigate((navigation) => {
    const { from, to } = navigation
    const entry = page.state.search
    restoreSearchFocus =
      navigation.type === 'popstate' &&
      navigation.delta < 0 &&
      from?.url.pathname === searchPath &&
      to?.url.pathname !== searchPath &&
      entry !== undefined &&
      !entry.direct
  })

  afterNavigate(async () => {
    if (restoreSearchFocus) {
      restoreSearchFocus = false
      await tick()
      topbar?.focusSearch()
    }
  })
</script>

<svelte:head>
  {#if !visible}<title>{m.nav_page_title({ name: m.shell_not_found() })}</title>{/if}
</svelte:head>
<a class="skip" href="#content">{m.shell_skip_to_content()}</a>
<div class="app">
  <Sidebar {counts} {currentPath} {surface}>
    {#snippet footer()}
      <ThemeSwitcher />
      {@render localePicker?.()}
    {/snippet}
  </Sidebar>
  <div class="main">
    {#if !fullscreen}<Topbar {search} {surface} bind:this={topbar} />{/if}
    <main class={['content', { fullscreen }]} id="content" tabindex="-1">
      {#if visible}
        {@render children()}
      {:else}
        <NotFound pathname={currentPath} {surface} />
      {/if}
    </main>
  </div>
  {#if narrow.current && !fullscreen}<TabBar {counts} {currentPath} {localePicker} {surface} />{/if}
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

  .content.fullscreen {
    max-width: none;
    padding: 0;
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
