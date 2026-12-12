<script module lang="ts">
  import { goto } from '$app/navigation'
  import { page } from '$app/state'
  import { Code, ConnectError } from '@connectrpc/connect'
  import { stubDiscover } from '@storybook-helpers/discover-stub'
  import type { SearchRowInit } from '@storybook-helpers/discover-stub'
  import { fakeHistory } from '@storybook-helpers/search-history'
  import { desktop, phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { link } from '@storybook/sveltekit/navigation.mock'
  import { expect, mocked, userEvent, waitFor, within } from 'storybook/test'
  import { tick } from 'svelte'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import { SearchKind } from '@/gen/armadarr/v1/requests_pb'
  import type { SearchGlobalResponse } from '@/gen/armadarr/v1/requests_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'

  import SearchPage from './search-page.svelte'
  import { openedEntry } from './search-url'

  const { Story } = defineMeta({ component: SearchPage, parameters: { layout: 'fullscreen' }, title: 'Features/Search' })

  const { MOVIE, PERSON, SERIES } = SearchKind

  // TMDB's first page, in its order. The catalog holds series 81 and movie 7.
  const rows: SearchRowInit[] = [
    { kind: SERIES, name: 'Dune: Prophecy', tmdbId: 7, year: 2024 },
    { kind: PERSON, name: 'Ana Ruiz', tmdbId: 7 },
    { kind: MOVIE, name: 'Dune: Part Three', tmdbId: 18, year: 2026 },
    { inLibrary: true, kind: SERIES, name: 'Dune: The Sisterhood', tmdbId: 81, year: 2019 },
    { inLibrary: true, kind: MOVIE, name: 'Dune', tmdbId: 7, year: 1984 },
  ]
  const credits: SearchRowInit[] = [
    { kind: SERIES, name: 'Arrakis', tmdbId: 9, year: 2022 },
    { inLibrary: true, kind: MOVIE, name: 'Dune', tmdbId: 7, year: 1984 },
    { kind: MOVIE, name: 'Salt', tmdbId: 5, year: 2010 },
    { kind: MOVIE, name: 'Heat', tmdbId: 9, year: 1995 },
  ]
  const persons = { 7: { name: 'Ana Ruiz', titles: credits } }

  const dune = stubDiscover({ persons, search: () => rows })
  const duneNarrow = stubDiscover({ persons, search: () => rows })
  const walking = stubDiscover({ persons, search: () => rows })
  const direct = stubDiscover({ persons, search: () => rows })
  const reload = stubDiscover({ persons, search: () => rows })
  const directPerson = stubDiscover({ persons, search: () => rows })
  const opening = stubDiscover({ persons, search: () => rows })
  const publicDropdown = stubDiscover({ persons, search: () => rows })
  const publicPage = stubDiscover({ persons, search: () => rows })
  const keyboard = stubDiscover({ persons, search: () => rows })

  const heldSearch = () => {
    let gate = Promise.withResolvers<void>()
    let answer: Promise<SearchGlobalResponse> | undefined = undefined
    const stub = stubDiscover({
      search: async ({ query }) => {
        if (query === 'dun') {
          await gate.promise
          return [{ kind: MOVIE, name: 'Dun Laoghaire', tmdbId: 1 }]
        }
        return [{ kind: MOVIE, name: 'Dune', tmdbId: 2, year: 1984 }]
      },
    })
    return {
      ...stub,
      client: {
        ...stub.client,
        searchGlobal: (request: Parameters<typeof stub.client.searchGlobal>[0]) => {
          const read = stub.client.searchGlobal(request)
          if (request.query === 'dun') {
            answer = read
          }
          return read
        },
      },
      async finish() {
        gate.resolve()
        await answer
        await tick()
      },
      reset() {
        stub.reset()
        gate = Promise.withResolvers<void>()
        answer = undefined
      },
    }
  }
  const stale = heldSearch()
  const stalePage = heldSearch()

  let searches = 0
  const failing = stubDiscover({
    search: () => {
      searches += 1
      if (searches === 1) {
        throw new ConnectError('the provider is not answering', Code.Unavailable)
      }
      return rows
    },
  })
  const missingPerson = stubDiscover({ persons, search: () => rows })

  type Stub = ReturnType<typeof stubDiscover>

  const groupsOf = (canvas: ReturnType<typeof within>) => {
    const region = results(canvas)
    const role = region.queryByRole('listbox') === null ? 'region' : 'group'
    return region
      .getAllByRole('heading', { level: 2 })
      .map((heading) => [
        heading.textContent,
        [...region.getByRole(role, { name: heading.textContent ?? '' }).querySelectorAll('a, button')].map(
          (row) => row.querySelector('b')?.textContent
        ),
      ])
  }

  const results = (canvas: ReturnType<typeof within>) => within(canvas.getByRole('region', { name: 'Search results' }))

  const mixed = [
    ['In your library', ['Dune: The Sisterhood', 'Dune']],
    ['More results', ['Dune: Prophecy', 'Ana Ruiz', 'Dune: Part Three']],
  ]
  const personTitles = [
    ['In your library', ['Dune']],
    ['More results', ['Arrakis', 'Salt', 'Heat']],
  ]

  const typeInto = async (canvas: ReturnType<typeof within>, text: string) => {
    const field = canvas.getByRole('combobox', { name: 'Search' })
    await userEvent.click(field)
    await userEvent.type(field, text)
    return field
  }

  let trail: ReturnType<typeof fakeHistory> | undefined = undefined
  const open = (stub: Stub, entries: Parameters<typeof fakeHistory>[0]) => () => {
    stub.reset()
    mocked(goto).mockClear()
    const history = fakeHistory(entries)
    trail = history
    return () => history.restore()
  }
  const currentTrail = () => {
    if (trail === undefined) {
      throw new Error('the story opened no history')
    }
    return trail
  }

  const dropdownPlays = {
    person: async (canvas: ReturnType<typeof within>, stub: Stub) => {
      const field = await typeInto(canvas, 'dune')
      await waitFor(() => expect(results(canvas).queryByRole('option', { name: /Dune: Prophecy/ })).not.toBeNull())
      await userEvent.click(results(canvas).getByRole('option', { name: /Ana Ruiz/ }))

      // The person's titles replace the results, and the route stays where it was.
      await expect(await results(canvas).findByText('Ana Ruiz · 4 titles')).toBeVisible()
      await waitFor(() => expect(groupsOf(canvas)).toEqual(personTitles))
      await expect(stub.listPersonTitles).toHaveBeenCalledTimes(1)
      await expect(mocked(stub.listPersonTitles).mock.calls[0]?.[0]).toMatchObject({ personId: 7 })
      await expect(goto).not.toHaveBeenCalled()
      await expect(page.url.pathname).toBe('/')
      await expect(field).toHaveFocus()
      await expect(within(results(canvas).getByRole('listbox')).queryByRole('button', { name: 'Back to results' })).toBeNull()

      await userEvent.click(results(canvas).getByRole('button', { name: 'Back to results' }))
      await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
      await expect(field).toHaveFocus()
      await expect(results(canvas).getByRole('option', { name: /Ana Ruiz/ })).toHaveAttribute('aria-selected', 'true')
      await expect(stub.searchGlobal).toHaveBeenCalledTimes(1)
    },
    results: async (canvas: ReturnType<typeof within>, stub: Stub) => {
      await typeInto(canvas, 'dune')
      await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
      await expect(results(canvas).getByText('5 results')).toBeVisible()
      // One search for the typed text, and no page of the person's titles.
      await expect(stub.searchGlobal).toHaveBeenCalledTimes(1)
      await expect(mocked(stub.searchGlobal).mock.calls[0]?.[0]).toMatchObject({ query: 'dune' })
      await expect(stub.listPersonTitles).not.toHaveBeenCalled()
    },
  }

  const pagePlays = {
    results: async (canvas: ReturnType<typeof within>, stub: Stub) => {
      await expect(canvas.queryByRole('navigation', { name: 'Main' })).toBeNull()
      await expect(canvas.queryByRole('banner')).toBeNull()
      const field = await canvas.findByRole('textbox', { name: 'Search' })
      await expect(field).toHaveFocus()
      await expect(canvas.queryByRole('region', { name: 'Search results' })).toBeNull()
      await userEvent.type(field, 'dune')
      await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
      await expect(stub.searchGlobal).toHaveBeenCalledTimes(1)
      await expect(mocked(stub.searchGlobal).mock.calls[0]?.[0]).toMatchObject({ query: 'dune' })
    },
  }
</script>

{#snippet dropdown(stub: Stub, surface: Surface)}
  <AppShell currentPath="/requests" search={stub.client} {surface}>
    <h1>Requests</h1>
  </AppShell>
{/snippet}

{#snippet searchPage(stub: Stub, surface: Surface)}
  <AppShell currentPath="/discover/search" search={stub.client} {surface}>
    <SearchPage client={stub.client} />
  </AppShell>
{/snippet}

<Story name="Dropdown" asChild globals={desktop} beforeEach={() => dune.reset()}>
  {@render dropdown(dune, Surface.PRIVATE)}
</Story>

<Story
  name="Page"
  asChild
  globals={phone}
  beforeEach={open(duneNarrow, [{ url: '/requests' }, { state: { search: openedEntry }, url: '/discover/search' }])}
>
  {@render searchPage(duneNarrow, Surface.PRIVATE)}
</Story>

<Story
  name="Dropdown groups the results, private surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => dune.reset()}
  play={async ({ canvasElement }) => dropdownPlays.results(within(canvasElement), dune)}
>
  {@render dropdown(dune, Surface.PRIVATE)}
</Story>

<Story
  name="Dropdown groups the results, public surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => publicDropdown.reset()}
  play={async ({ canvasElement }) => dropdownPlays.results(within(canvasElement), publicDropdown)}
>
  {@render dropdown(publicDropdown, Surface.PUBLIC)}
</Story>

<Story
  name="Dropdown opens a person's titles in place, private surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    dune.reset()
    mocked(goto).mockClear()
  }}
  play={async ({ canvasElement }) => dropdownPlays.person(within(canvasElement), dune)}
>
  {@render dropdown(dune, Surface.PRIVATE)}
</Story>

<Story
  name="Dropdown opens a person's titles in place, public surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    publicDropdown.reset()
    mocked(goto).mockClear()
  }}
  play={async ({ canvasElement }) => dropdownPlays.person(within(canvasElement), publicDropdown)}
>
  {@render dropdown(publicDropdown, Surface.PUBLIC)}
</Story>

<Story
  name="Dropdown selects a title"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    dune.reset()
    mocked(link).mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await typeInto(canvas, 'dune')
    const library = await results(canvas).findByRole('option', { name: /^Dune Movie · 1984/ })
    await expect(library).toHaveAttribute('href', '/movie/7')
    await userEvent.click(library)
    await expect(link).toHaveBeenCalledWith('/movie/7', expect.anything())

    await waitFor(() => expect(canvas.queryByRole('region', { name: 'Search results' })).toBeNull())

    await userEvent.click(canvas.getByRole('combobox', { name: 'Search' }))
    await userEvent.click(await results(canvas).findByRole('option', { name: /Dune: Part Three/ }))
    await expect(link).toHaveBeenLastCalledWith('/movie/18', expect.anything())
    await expect(link).toHaveBeenCalledTimes(2)
  }}
>
  {@render dropdown(dune, Surface.PRIVATE)}
</Story>

<Story
  name="Dropdown answers only the current text"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => stale.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const field = await typeInto(canvas, 'dun')
    await waitFor(() => expect(stale.searchGlobal).toHaveBeenCalledTimes(1))
    await userEvent.type(field, 'e')
    await waitFor(() => expect(stale.searchGlobal).toHaveBeenCalledTimes(2))
    await expect(await results(canvas).findByRole('option', { name: /^Dune/ })).toBeVisible()

    await stale.finish()
    await expect(results(canvas).queryByText('Dun Laoghaire')).toBeNull()
    await expect(results(canvas).getByRole('option', { name: /^Dune/ })).toBeVisible()
    await expect(results(canvas).getByText('1 result')).toBeVisible()
  }}
>
  {@render dropdown(stale, Surface.PRIVATE)}
</Story>

<Story
  name="Dropdown reports a failed search"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    searches = 0
    failing.reset()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await typeInto(canvas, 'dune')
    await expect(await results(canvas).findByText('The search failed. Something went wrong. the provider is not answering')).toBeVisible()
    await expect(within(results(canvas).getByRole('listbox')).queryByRole('button', { name: 'Try again' })).toBeNull()
    await userEvent.click(results(canvas).getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
    await expect(failing.searchGlobal).toHaveBeenCalledTimes(2)
  }}
>
  {@render dropdown(failing, Surface.PRIVATE)}
</Story>

<Story
  name="Dropdown reports a person it cannot read"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    missingPerson.reset()
    missingPerson.listPersonTitles.mockRejectedValueOnce(new ConnectError('missing provider name', Code.NotFound))
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await typeInto(canvas, 'dune')
    await userEvent.click(await results(canvas).findByRole('option', { name: /Ana Ruiz/ }))
    await expect(await results(canvas).findByRole('alert')).toHaveTextContent(
      'The titles could not be read. Something went wrong. missing provider name'
    )
    await userEvent.click(results(canvas).getByRole('button', { name: 'Try again' }))
    await expect(await results(canvas).findByText('Ana Ruiz · 4 titles')).toBeVisible()
    await userEvent.click(results(canvas).getByRole('button', { name: 'Back to results' }))
    await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
  }}
>
  {@render dropdown(missingPerson, Surface.PRIVATE)}
</Story>

<Story
  name="Keyboard and shortcut"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    keyboard.reset()
    mocked(link).mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.keyboard('{Meta>}k{/Meta}')
    const field = canvas.getByRole('combobox', { name: 'Search' })
    await expect(field).toHaveFocus()
    await expect(field).toHaveAttribute('aria-expanded', 'false')
    await expect(canvas.queryByRole('listbox')).toBeNull()

    await userEvent.type(field, 'dune')
    await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
    await userEvent.keyboard('{ArrowDown}')
    const first = results(canvas).getByRole('option', { name: /Dune: The Sisterhood/ })
    await expect(field).toHaveAttribute('aria-activedescendant', first.id)
    await expect(field).toHaveFocus()
    await userEvent.keyboard('{ArrowDown}{ArrowDown}')
    const third = results(canvas).getByRole('option', { name: /Dune: Prophecy/ })
    await expect(field).toHaveAttribute('aria-activedescendant', third.id)
    await expect(field).toHaveFocus()
    await userEvent.keyboard('{Enter}')
    await expect(link).toHaveBeenCalledWith('/tv/7', expect.anything())

    await userEvent.click(field)
    await userEvent.keyboard('{Escape}')
    await expect(field).toHaveAttribute('aria-expanded', 'false')
    await expect(field).toHaveFocus()
  }}
>
  {@render dropdown(keyboard, Surface.PRIVATE)}
</Story>

<Story
  name="Narrow top bar field opens the search page"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={() => {
    opening.reset()
    mocked(goto).mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const trigger = await canvas.findByRole('link', { name: 'Search movies, series and people' })
    await expect(trigger).toHaveAttribute('href', '/discover/search')
    await expect(canvas.queryByRole('textbox', { name: 'Search' })).toBeNull()

    await userEvent.click(trigger)
    await expect(goto).toHaveBeenCalledWith('/discover/search', { persistState: true, state: { search: { depth: 1 } } })

    mocked(goto).mockClear()
    await userEvent.keyboard('{Meta>}k{/Meta}')
    await expect(goto).toHaveBeenCalledWith('/discover/search', { persistState: true, state: { search: { depth: 1 } } })
  }}
>
  {@render dropdown(opening, Surface.PUBLIC)}
</Story>

<Story
  name="Page shows the results on the private surface"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={open(duneNarrow, [{ url: '/requests' }, { state: { search: openedEntry }, url: '/discover/search' }])}
  play={async ({ canvasElement }) => pagePlays.results(within(canvasElement), duneNarrow)}
>
  {@render searchPage(duneNarrow, Surface.PRIVATE)}
</Story>

<Story
  name="Page shows the results on the public surface"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={open(publicPage, [{ url: '/requests' }, { state: { search: openedEntry }, url: '/discover/search' }])}
  play={async ({ canvasElement }) => pagePlays.results(within(canvasElement), publicPage)}
>
  {@render searchPage(publicPage, Surface.PUBLIC)}
</Story>

<Story
  name="Page keeps its state in the address and in history"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={open(walking, [{ url: '/requests' }, { state: { search: openedEntry }, url: '/discover/search' }])}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const field = await canvas.findByRole('textbox', { name: 'Search' })
    await userEvent.type(field, 'dune')

    // Typing replaces the entry: the address holds the query, and history holds one search entry.
    await waitFor(() => expect(currentTrail().current).toBe('/discover/search?q=dune'))
    await expect(currentTrail().addresses).toEqual(['/requests', '/discover/search?q=dune'])
    await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))

    // Selecting a person pushes an entry, whose address names them.
    await userEvent.click(results(canvas).getByRole('button', { name: /Ana Ruiz/ }))
    await expect(await results(canvas).findByText('Ana Ruiz · 4 titles')).toBeVisible()
    await expect(currentTrail().current).toBe('/discover/search?q=dune&person=7')
    await expect(currentTrail().addresses).toEqual(['/requests', '/discover/search?q=dune', '/discover/search?q=dune&person=7'])
    await waitFor(() => expect(groupsOf(canvas)).toEqual(personTitles))

    // Back shows the results of dune again, with the person focused.
    history.back()
    await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
    await expect(currentTrail().current).toBe('/discover/search?q=dune')
    await expect(results(canvas).getByRole('button', { name: /Ana Ruiz/ })).toHaveFocus()
    await expect(field).toHaveValue('dune')

    // Cancel steps back past the search entry to where the page was opened from.
    await userEvent.click(canvas.getByRole('button', { name: 'Cancel' }))
    await expect(currentTrail().go).toHaveBeenLastCalledWith(-1)
    await expect(currentTrail().current).toBe('/requests')
  }}
>
  {@render searchPage(walking, Surface.PRIVATE)}
</Story>

<Story
  name="Page Cancel from a person's titles leaves every search entry"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={open(walking, [{ url: '/requests' }, { state: { search: openedEntry }, url: '/discover/search' }])}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.type(await canvas.findByRole('textbox', { name: 'Search' }), 'dune')
    await userEvent.click(await results(canvas).findByRole('button', { name: /Ana Ruiz/ }))
    await expect(await results(canvas).findByText('Ana Ruiz · 4 titles')).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Cancel' }))
    await expect(currentTrail().go).toHaveBeenLastCalledWith(-2)
    await expect(currentTrail().current).toBe('/requests')
  }}
>
  {@render searchPage(walking, Surface.PRIVATE)}
</Story>

<Story
  name="Page opened directly cancels to Discover"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={open(direct, [{ url: '/discover/search?q=dune' }])}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
    await expect(canvas.getByRole('textbox', { name: 'Search' })).toHaveValue('dune')
    await userEvent.click(canvas.getByRole('button', { name: 'Cancel' }))
    await expect(goto).toHaveBeenLastCalledWith('/discover', { replace: true })
    await expect(currentTrail().current).toBe('/discover')
    await expect(currentTrail().go).not.toHaveBeenCalled()
  }}
>
  {@render searchPage(direct, Surface.PRIVATE)}
</Story>

<Story
  name="Page reloaded on a person"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={open(reload, [
    { url: '/requests' },
    { state: { search: { depth: 1 } }, url: '/discover/search?q=dune' },
    { state: { search: { depth: 2, fromResults: true } }, url: '/discover/search?q=dune&person=7' },
  ])}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    // The address alone restores the person's name and titles, and asks for no results.
    await expect(await results(canvas).findByText('Ana Ruiz · 4 titles')).toBeVisible()
    await waitFor(() => expect(groupsOf(canvas)).toEqual(personTitles))
    await expect(canvas.getByRole('textbox', { name: 'Search' })).toHaveValue('dune')
    await expect(results(canvas).getByRole('button', { name: 'Back to results' })).toHaveFocus()
    await expect(reload.searchGlobal).not.toHaveBeenCalled()

    // Back to results steps back to the entry before, whose results the page reads then.
    await userEvent.click(results(canvas).getByRole('button', { name: 'Back to results' }))
    await expect(currentTrail().current).toBe('/discover/search?q=dune')
    await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
    await expect(results(canvas).getByRole('button', { name: /Ana Ruiz/ })).toHaveFocus()
    await expect(reload.searchGlobal).toHaveBeenCalledTimes(1)
  }}
>
  {@render searchPage(reload, Surface.PRIVATE)}
</Story>

<Story
  name="Page opened directly on a person"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={open(directPerson, [{ url: '/discover/search?q=dune&person=7' }])}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await results(canvas).findByText('Ana Ruiz · 4 titles')).toBeVisible()

    // Nothing in this page came before the titles, so Back to results replaces their entry.
    await userEvent.click(results(canvas).getByRole('button', { name: 'Back to results' }))
    await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
    await expect(currentTrail().addresses).toEqual(['/discover/search?q=dune'])
    await expect(results(canvas).getByRole('button', { name: /Ana Ruiz/ })).toHaveFocus()

    await userEvent.click(results(canvas).getByRole('button', { name: /Ana Ruiz/ }))
    await expect(await results(canvas).findByText('Ana Ruiz · 4 titles')).toBeVisible()
    await userEvent.click(canvas.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(currentTrail().current).toBe('/discover'))
    await expect(currentTrail().go).toHaveBeenCalledWith(-1)
  }}
>
  {@render searchPage(directPerson, Surface.PRIVATE)}
</Story>

<Story
  name="Page selects a title"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={() => {
    mocked(link).mockClear()
    return open(duneNarrow, [{ url: '/requests' }, { state: { search: openedEntry }, url: '/discover/search?q=dune' }])()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
    await userEvent.click(results(canvas).getByRole('link', { name: /Dune: Part Three/ }))
    await expect(link).toHaveBeenCalledWith('/movie/18', expect.anything())
  }}
>
  {@render searchPage(duneNarrow, Surface.PRIVATE)}
</Story>

<Story
  name="Page answers only the current text"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={open(stalePage, [{ url: '/requests' }, { state: { search: openedEntry }, url: '/discover/search' }])}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const field = await canvas.findByRole('textbox', { name: 'Search' })
    await userEvent.type(field, 'dun')
    await waitFor(() => expect(stalePage.searchGlobal).toHaveBeenCalledTimes(1))
    await userEvent.type(field, 'e')
    await waitFor(() => expect(stalePage.searchGlobal).toHaveBeenCalledTimes(2))
    await expect(await results(canvas).findByRole('link', { name: /^Dune/ })).toBeVisible()

    await stalePage.finish()
    await expect(results(canvas).queryByText('Dun Laoghaire')).toBeNull()
    await expect(currentTrail().current).toBe('/discover/search?q=dune')
  }}
>
  {@render searchPage(stalePage, Surface.PRIVATE)}
</Story>

<Story
  name="Dismissal discards credits and keeps the query results"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => dune.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const field = await typeInto(canvas, 'dune')
    await userEvent.click(await results(canvas).findByRole('option', { name: /Ana Ruiz/ }))
    await results(canvas).findByText('Ana Ruiz · 4 titles')
    await userEvent.click(canvas.getByRole('heading', { name: 'Requests' }))
    await expect(field).toHaveAttribute('aria-expanded', 'false')
    await userEvent.click(field)
    await waitFor(() => expect(groupsOf(canvas)).toEqual(mixed))
    await expect(dune.listPersonTitles).toHaveBeenCalledTimes(1)
  }}
>
  {@render dropdown(dune, Surface.PRIVATE)}
</Story>
