<script lang="ts">
  import { goto, snapshot } from '$app/navigation'
  import { page } from '$app/state'
  import type { Client } from '@connectrpc/connect'
  import { onDestroy, onMount, tick, untrack } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import SearchInput from '@/components/ui/forms/search-input/search-input.svelte'
  import type { RequestService, SearchRow } from '@/gen/armadarr/v1/requests_pb'
  import { m } from '@/lib/paraglide/messages'

  import { navigateRows } from './search-keys'
  import SearchResults from './search-results.svelte'
  import { rowKey } from './search-rows'
  import { SearchSession } from './search-session.svelte'
  import { leaveSearch, personEntry, readSearch, resultsEntry, searchHref } from './search-url'

  interface SearchFocus {
    key: string
    scroll?: number
  }

  interface Props {
    client: Client<typeof RequestService>
  }

  const { client }: Props = $props()

  const session = new SearchSession(untrack(() => client))
  onDestroy(() => session.dispose())

  let field: HTMLInputElement | null = $state(null)
  let results: ReturnType<typeof SearchResults> | undefined = $state()
  let pending = $state.raw<SearchFocus>()
  let outgoing: { url: typeof page.url; focus: SearchFocus } | undefined = undefined
  let navigating = 0
  let leavingDirect = false

  const shownRows = $derived(session.person === undefined ? session.rows : session.titles?.titles)

  const focusPending = () => {
    if (pending === undefined || results === undefined || (shownRows === undefined && pending.key !== 'field' && pending.key !== 'back')) {
      return
    }
    const { key, scroll } = pending
    pending = undefined
    results.scroll(scroll)
    if (key === 'field') {
      field?.focus({ preventScroll: true })
    } else if (key === 'back') {
      results.focusBack()
    } else if (!results.focusRow(key)) {
      field?.focus({ preventScroll: true })
    }
  }

  $effect(() => focusPending())

  const showResults = () => {
    const previous = session.person
    session.hidePerson()
    session.ensure()
    if (previous !== undefined) {
      pending ??= { key: `person:${previous}` }
    }
  }

  const sync = () => {
    const { person, query } = readSearch(page.url)
    session.set(query)
    if (person === undefined) {
      showResults()
    } else if (person !== session.person) {
      void session.showPerson(person)
    }
  }

  $effect(() => {
    void page.url
    if (leavingDirect) {
      if (!page.state.search?.depth) {
        leavingDirect = false
        void goto('/discover', { replace: true })
      }
    } else if (navigating === 0) {
      untrack(sync)
    }
  })

  const replaceAddress = async (href: string, state: App.PageState, replace: boolean) => {
    navigating += 1
    try {
      await goto(href, { persistState: true, replace, reset: false, state })
    } finally {
      navigating -= 1
    }
  }

  onMount(() => {
    pending ??= { key: readSearch(page.url).person === undefined ? 'field' : 'back' }
  })

  const rememberSelection = (row: SearchRow) => {
    outgoing = { focus: { key: rowKey(row), scroll: results?.scroll() }, url: page.url }
  }

  snapshot<SearchFocus | undefined>({
    capture: () => (outgoing?.url === page.url ? outgoing.focus : undefined),
    restore: (focus) => {
      if (focus !== undefined) {
        outgoing = { focus, url: page.url }
        pending = focus
      }
    },
  })

  const typed = (text: string) => {
    session.input(text)
    void replaceAddress(searchHref(text), { search: resultsEntry(page.state.search) }, true)
  }

  const choosePerson = async (row: SearchRow) => {
    rememberSelection(row)
    void session.showPerson(row.tmdbId)
    void replaceAddress(searchHref(session.text, row.tmdbId), { search: personEntry(page.state.search) }, false)
    await tick()
    results?.focusBack()
  }

  const backToResults = () => {
    if (page.state.search?.fromResults) {
      history.back()
      return
    }
    showResults()
    void replaceAddress(searchHref(session.text), { search: resultsEntry(page.state.search) }, true)
  }

  const cancel = () => {
    const { back, replaceWithDiscover } = leaveSearch(page.state.search)
    if (back > 0) {
      leavingDirect = replaceWithDiscover
      history.go(-back)
    } else {
      void goto('/discover', { replace: true })
    }
  }

  const onkeydown = (event: KeyboardEvent) => {
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
      event.preventDefault()
      field?.focus({ preventScroll: true })
      field?.select()
      return
    }
    if (event.key === 'Escape') {
      event.preventDefault()
      if (session.person === undefined) {
        cancel()
      } else {
        backToResults()
      }
      return
    }
    navigateRows(event, field ?? undefined, results?.rowElements() ?? [], document.activeElement)
  }
</script>

<svelte:head><title>{m.nav_page_title({ name: m.common_search() })}</title></svelte:head>

<svelte:window {onkeydown} />

<div class="page">
  <h1 class="visually-hidden">{m.common_search()}</h1>
  <div class="tools" role="search">
    <SearchInput
      autocomplete="off"
      label={m.common_search()}
      placeholder={m.search_placeholder()}
      bind:ref={field}
      bind:value={() => session.text, typed}
    />
    <Button onclick={cancel} variant="ghost">{m.common_cancel()}</Button>
  </div>
  <SearchResults onback={backToResults} onperson={choosePerson} ontitle={rememberSelection} {session} variant="page" bind:this={results} />
</div>

<style>
  .page {
    display: flex;
    flex-direction: column;
    height: 100dvh;
    padding: env(safe-area-inset-top) 0 env(safe-area-inset-bottom);
  }

  .tools {
    display: flex;
    align-items: center;
    gap: var(--s-2);
    padding: var(--s-2) var(--gutter);
    border-bottom: 1px solid var(--line);
  }

  .tools :global(.search) {
    height: 44px;
    min-width: 0;
    max-width: none;
  }

  .tools :global(input) {
    font-size: 16px;
  }

  .tools :global(.button) {
    min-height: 44px;
    color: var(--accent-text);
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    margin: -1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
</style>
