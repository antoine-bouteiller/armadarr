<script lang="ts">
  import { startLink } from '@/components/navigation/surface-routes'
  import SearchInput from '@/components/ui/forms/search-input/search-input.svelte'
  import type { Surface } from '@/gen/armadarr/v1/session_pb'
  import { m } from '@/lib/paraglide/messages'

  const { surface }: { surface: Surface } = $props()

  let search = $state<HTMLInputElement | null>(null)

  const focusSearch = (event: KeyboardEvent) => {
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
      event.preventDefault()
      search?.focus()
    }
  }
</script>

<svelte:window onkeydown={focusSearch} />

<header class="topbar">
  <a aria-label="Armadarr" class="brand" href={startLink(surface).href}>
    <img alt="" height="28" src="/icon.svg" width="28" />
  </a>
  <div class="search">
    <SearchInput label={m.common_search()} placeholder={m.shell_search_placeholder()} shortcut="⌘K" bind:ref={search} />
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
