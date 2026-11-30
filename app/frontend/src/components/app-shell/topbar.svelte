<script lang="ts">
  import SearchInput from '@/components/ui/forms/search-input/search-input.svelte'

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
  <div class="search">
    <SearchInput label="Search" placeholder="Search movies, series and people" shortcut="⌘K" bind:ref={search} />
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
    justify-content: center;
  }
</style>
