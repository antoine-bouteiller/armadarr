<script lang="ts">
  import { goto } from '$app/navigation'
  import type { Client } from '@connectrpc/connect'
  import { MediaQuery } from 'svelte/reactivity'

  import { searchPath, startLink } from '@/components/navigation/surface-routes'
  import Search from '@/components/ui/data-display/icons/search.svelte'
  import GlobalSearch from '@/features/search/global-search.svelte'
  import { openedEntry } from '@/features/search/search-url'
  import type { RequestService } from '@/gen/armadarr/v1/requests_pb'
  import type { Surface } from '@/gen/armadarr/v1/session_pb'
  import { requestClient } from '@/lib/client/api'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    /** What the search reads. */
    search?: Client<typeof RequestService>
    surface: Surface
  }

  const { search = requestClient, surface }: Props = $props()

  const narrow = new MediaQuery('(max-width: 860px)')

  let trigger: HTMLAnchorElement | undefined = $state()
  export const focusSearch = () => trigger?.focus({ preventScroll: true })

  let dropdown = $state<{ focus: () => void }>()

  // The page keeps the opener one step back, so Cancel can leave every search entry.
  const openPage = () => goto(searchPath, { persistState: true, state: { search: openedEntry } })

  const openFromLink = (event: MouseEvent) => {
    if (event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey) {
      event.preventDefault()
      void openPage()
    }
  }

  const shortcut = (event: KeyboardEvent) => {
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
      event.preventDefault()
      if (narrow.current) {
        void openPage()
      } else {
        dropdown?.focus()
      }
    }
  }
</script>

<svelte:window onkeydown={shortcut} />

<header class="topbar">
  <a aria-label="Armadarr" class="brand" href={startLink(surface).href}>
    <img alt="" height="28" src="/icon.svg" width="28" />
  </a>
  <div class="search">
    {#if narrow.current}
      <a bind:this={trigger} class="trigger" href={searchPath} onclick={openFromLink}>
        <Search />
        <span>{m.shell_search_placeholder()}</span>
      </a>
    {:else}
      <GlobalSearch client={search} bind:this={dropdown} />
    {/if}
  </div>
</header>

<style>
  .topbar {
    position: sticky;
    top: 0;
    z-index: var(--z-topbar);
    display: flex;
    align-items: center;
    height: var(--topbar);
    padding: 0 var(--gutter);
    border-bottom: 1px solid var(--line);
    background: color-mix(in oklab, var(--bg) 85%, transparent);
    backdrop-filter: blur(14px) saturate(140%);
  }

  .search {
    display: flex;
    flex: 1;
    min-width: 0;
    justify-content: center;
  }

  .trigger {
    display: flex;
    flex: 1;
    align-items: center;
    gap: var(--s-2);
    min-width: 0;
    height: 38px;
    padding: 0 var(--s-3);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    color: var(--text-faint);
  }

  .trigger span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .brand {
    display: none;
  }

  .brand img {
    border-radius: 7px;
  }

  @media (max-width: 860px) {
    .topbar {
      gap: var(--s-3);
    }

    .brand {
      display: flex;
      flex: none;
    }
  }
</style>
