<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import { onDestroy, tick, untrack } from 'svelte'
  import type { HTMLInputAttributes } from 'svelte/elements'

  import SearchInput from '@/components/ui/forms/search-input/search-input.svelte'
  import type { RequestService, SearchRow } from '@/gen/armadarr/v1/requests_pb'
  import { m } from '@/lib/paraglide/messages'

  import SearchResults from './search-results.svelte'
  import { arrowTarget, rowKey } from './search-rows'
  import { SearchSession } from './search-session.svelte'

  interface Props {
    client: Client<typeof RequestService>
  }

  const { client }: Props = $props()

  const session = new SearchSession(untrack(() => client))
  onDestroy(() => session.dispose())
  const listId = $props.id()

  let root: HTMLElement | undefined = $state()
  let field: HTMLInputElement | null = $state(null)
  let results: ReturnType<typeof SearchResults> | undefined = $state()
  let dismissed = $state(true)
  const shown = $derived(!dismissed && !session.idle)
  let active = $state<string>()
  const combobox = $derived({
    'aria-activedescendant': shown && active !== undefined ? `${listId}-${active}` : undefined,
    'aria-autocomplete': 'list',
    'aria-controls': shown ? listId : undefined,
    'aria-expanded': shown,
    role: 'combobox',
  } satisfies HTMLInputAttributes)
  let returnTo: { key: string; scroll: number } | undefined = undefined

  export const focus = () => {
    dismissed = false
    field?.focus()
  }

  const close = () => {
    dismissed = true
    active = undefined
    returnTo = undefined
    session.hidePerson()
  }

  const typed = (text: string) => {
    dismissed = false
    active = undefined
    returnTo = undefined
    session.input(text)
  }

  const choosePerson = (row: SearchRow) => {
    returnTo = { key: rowKey(row), scroll: results?.scroll() ?? 0 }
    active = undefined
    field?.focus()
    void session.showPerson(row.tmdbId)
    results?.scroll(0)
  }

  const backToResults = async () => {
    const target = returnTo
    returnTo = undefined
    active = target?.key
    field?.focus()
    session.hidePerson()
    session.ensure()
    await tick()
    results?.scroll(target?.scroll)
  }

  const within = (target: EventTarget | null) => target instanceof Node && root?.contains(target) === true

  const moveActive = async (key: 'ArrowDown' | 'ArrowUp') => {
    if (!shown) {
      if (key === 'ArrowUp') {
        return
      }
      dismissed = false
      await tick()
    }
    const rows = results?.rowElements() ?? []
    const current = rows.findIndex((row) => row.dataset['key'] === active)
    const next = rows[arrowTarget(key, current, rows.length)]
    active = next?.dataset['key']
    next?.scrollIntoView({ block: 'nearest' })
  }

  const activateActive = (event: KeyboardEvent) => {
    const rows = results?.rowElements() ?? []
    const row = rows.find((candidate) => candidate.dataset['key'] === active) ?? rows[0]
    if (row !== undefined) {
      event.preventDefault()
      row.click()
    }
  }

  const onkeydown = (event: KeyboardEvent) => {
    if (!within(event.target)) {
      return
    }
    if (event.key === 'Escape' && shown) {
      event.preventDefault()
      event.stopPropagation()
      if (session.person === undefined) {
        field?.focus()
        close()
      } else {
        void backToResults()
      }
      return
    }
    if (event.target !== field || session.idle) {
      return
    }
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      void moveActive(event.key)
    } else if (event.key === 'Enter' && shown) {
      activateActive(event)
    }
  }

  const onfocusin = (event: FocusEvent) => {
    if (within(event.target)) {
      dismissed = false
    }
  }

  const onfocusout = (event: FocusEvent) => {
    if (event.relatedTarget instanceof Node && !within(event.relatedTarget)) {
      close()
    }
  }

  const onclick = (event: MouseEvent) => {
    if (event.target === field) {
      dismissed = false
    }
  }

  const onpointerdown = (event: PointerEvent) => {
    if (shown && !within(event.target)) {
      close()
    }
  }
</script>

<svelte:document {onclick} {onfocusin} {onfocusout} {onkeydown} {onpointerdown} />

<div aria-label={m.common_search()} bind:this={root} class="global-search" role="search">
  <SearchInput
    {...combobox}
    autocomplete="off"
    label={m.common_search()}
    placeholder={m.shell_search_placeholder()}
    shortcut="⌘K"
    bind:ref={field}
    bind:value={() => session.text, typed}
  />
  {#if shown}
    <SearchResults
      {active}
      id={listId}
      onback={backToResults}
      onperson={choosePerson}
      onretry={() => field?.focus()}
      ontitle={close}
      {session}
      variant="dropdown"
      bind:this={results}
    />
  {/if}
</div>

<style>
  .global-search {
    position: relative;
    display: flex;
    flex: 1;
    min-width: 0;
    max-width: 520px;
  }
</style>
