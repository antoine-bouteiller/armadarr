<script module lang="ts">
  import { create } from '@bufbuild/protobuf'
  import { timestampFromDate } from '@bufbuild/protobuf/wkt'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { builtIns, stubIndexers } from '@storybook-helpers/indexers-stub'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import { ErrorDetailSchema } from '@/gen/armadarr/v1/errors_pb'
  import { IndexerKind, IndexerSchema, IndexerService } from '@/gen/armadarr/v1/indexers_pb'
  import { IssueService } from '@/gen/armadarr/v1/issues_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { setLocale } from '@/lib/paraglide/runtime'

  import Indexers from './indexers.svelte'

  const { Story } = defineMeta({ component: Indexers, parameters: { layout: 'padded' }, title: 'Settings/Indexers' })

  const controls = stubIndexers()
  const duplicateName = stubIndexers()
  const backoffUntil = new Date(Date.now() + 30 * 24 * 60 * 60 * 1000)
  const longBackoff = stubIndexers([create(IndexerSchema, { ...builtIns[0], backoffUntil: timestampFromDate(backoffUntil), enabled: true })])
  const publicSurface = stubIndexers()
  const issueClient = createClient(
    IssueService,
    createRouterTransport((router) => {
      router.service(IssueService, {
        listIssues: () => ({
          issues: [{ id: 10, params: { failure: 'unreachable' }, reason: 'indexer_failing', scope: '2', source: 'indexers.calls', subject: '2' }],
        }),
      })
    })
  )
  const torznab = stubIndexers()
  const savedFeed = create(IndexerSchema, {
    hasApiKey: true,
    id: 6,
    kind: IndexerKind.TORZNAB,
    name: 'Library feed',
    rss: true,
    settings: {
      kind: { case: 'torznab', value: { movieCategories: [2040, 2099], seriesCategories: [5000], url: 'https://old.example.invalid/feed' } },
    },
  })
  const categoryRefresh = stubIndexers([...builtIns, savedFeed])
  const staleCategory = stubIndexers([...builtIns, savedFeed])
  const staleDraft = stubIndexers([...builtIns, savedFeed])
  const ygg = stubIndexers()
  const byparr = stubIndexers()
  const tier = stubIndexers()
  const nyaa = stubIndexers()
  const advanced = async (canvas: ReturnType<typeof within>, name: string) => {
    await userEvent.click(await canvas.findByRole('button', { name: `Advanced settings for ${name}` }))
    return within(await canvas.findByRole('dialog', { name: `${name} advanced settings` }))
  }

  const knaben = create(IndexerSchema, { id: 2, kind: IndexerKind.KNABEN, name: 'Knaben', rss: true })
  // Synthetic call rows. The browser only receives aggregated RPC responses.
  const calls = [
    { age: 1, kind: 'query', milliseconds: 200 },
    { age: 1, kind: 'grab' },
    { age: 10, kind: 'query', milliseconds: 800 },
    { age: 10, failed: true, kind: 'query' },
    { age: 10, kind: 'rss', milliseconds: 500 },
    { age: 91, kind: 'query', milliseconds: 100 },
  ]
  const client = createClient(
    IndexerService,
    createRouterTransport((router) => {
      router.service(IndexerService, {
        getIndexerStats: ({ days }) => {
          const recent = calls.filter((call) => call.age <= days)
          const timed = recent.flatMap((call) => (call.milliseconds === undefined ? [] : [call.milliseconds]))
          return {
            stats: [
              {
                failures: BigInt(recent.filter((call) => call.failed).length),
                grabs: BigInt(recent.filter((call) => call.kind === 'grab').length),
                indexerId: knaben.id,
                meanResponse: { nanos: (timed.reduce((sum, ms) => sum + ms, 0) * 1_000_000) / timed.length },
                queries: BigInt(recent.filter((call) => call.kind === 'query').length),
                rssQueries: BigInt(recent.filter((call) => call.kind === 'rss').length),
              },
            ],
          }
        },
        listIndexers: () => ({ indexers: [knaben] }),
      })
    })
  )
</script>

<Story
  name="Statistics periods"
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = within(await canvas.findByRole('listitem', { name: 'Knaben' }))
    const stat = (label: string) => row.getByText(label, { selector: 'dt' }).nextElementSibling
    await expect(await row.findByText('200 ms')).toBeVisible()
    await expect(stat('Queries')).toHaveTextContent(/^1$/)
    await expect(stat('RSS queries')).toHaveTextContent(/^0$/)
    await expect(stat('Grabs')).toHaveTextContent(/^1$/)
    await expect(stat('Failures')).toHaveTextContent(/^0$/)
    await userEvent.click(canvas.getByRole('button', { name: '30 days' }))
    await expect(await row.findByText('500 ms')).toBeVisible()
    await expect(stat('Queries')).toHaveTextContent(/^3$/)
    await expect(stat('RSS queries')).toHaveTextContent(/^1$/)
    await expect(stat('Grabs')).toHaveTextContent(/^1$/)
    await expect(stat('Failures')).toHaveTextContent(/^1$/)
    await expect(canvas.getByRole('button', { name: '30 days' })).toHaveAttribute('aria-pressed', 'true')
    await expect(canvas.getByRole('button', { name: '1 day' })).toBeEnabled()
    await expect(canvas.getByRole('button', { name: '90 days' })).toBeEnabled()
  }}
>
  <Indexers {client} />
</Story>

<Story
  name="Built-in controls"
  asChild
  beforeEach={() => controls.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = within(await canvas.findByRole('listitem', { name: 'Knaben' }))
    await expect(canvas.getAllByRole('switch')).toHaveLength(5)
    for (const control of canvas.getAllByRole('switch')) await expect(control).not.toBeChecked()
    const enabled = row.getByRole('switch', { name: 'Knaben enabled' })
    await userEvent.click(enabled)
    await waitFor(() => expect(enabled).toBeChecked())
    await userEvent.click(row.getByRole('button', { name: 'Test Knaben' }))
    await expect(await row.findByText(/Blocked.*410 ms/i)).toBeVisible()
    await userEvent.click(enabled)
    await waitFor(() => expect(enabled).not.toBeChecked())
    await expect(controls.updateIndexer).toHaveBeenNthCalledWith(1, expect.objectContaining({ id: 1, enabled: true }), expect.anything())
    await expect(controls.testIndexer).toHaveBeenCalledWith(expect.objectContaining({ id: 1 }), expect.anything())
    await expect(controls.updateIndexer).toHaveBeenNthCalledWith(2, expect.objectContaining({ id: 1, enabled: false }), expect.anything())
  }}
>
  <Indexers client={controls.client} />
</Story>

<Story
  name="Long backoff stays visible"
  asChild
  play={async ({ canvasElement }) => {
    const row = within(await within(canvasElement).findByRole('listitem', { name: 'Knaben' }))
    // Give any browser-overflowed timeout time to fire before checking the status.
    await new Promise((resolve) => setTimeout(resolve, 20))
    await expect(row.getByText('In backoff')).toBeVisible()
    await expect(row.getByText(backoffUntil.toLocaleTimeString())).toHaveAttribute('datetime', backoffUntil.toISOString())
  }}
>
  <Indexers client={longBackoff.client} />
</Story>

<Story
  name="YggReborn passkey is write-only"
  asChild
  tags={['!dev']}
  beforeEach={() => ygg.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = within(await canvas.findByRole('listitem', { name: 'YggReborn' }))
    const enabled = row.getByRole('switch', { name: 'YggReborn enabled' })
    await expect(enabled).toBeDisabled()
    await expect(row.getByRole('button', { name: 'Test YggReborn' })).toBeDisabled()
    const first = await advanced(canvas, 'YggReborn')
    const passkey = first.getByLabelText('Passkey')
    await expect(passkey).toHaveAttribute('type', 'password')
    await userEvent.type(passkey, 'fixture-passkey')
    await userEvent.click(first.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(enabled).toBeEnabled())
    await expect(enabled).not.toBeChecked()
    await expect(ygg.updateIndexer).toHaveBeenLastCalledWith(
      expect.objectContaining({ credentialChange: { case: 'passkey', value: 'fixture-passkey' } }),
      expect.anything()
    )
    await expect(ygg.updateIndexer.mock.lastCall?.[0].enabled).toBeUndefined()
    await userEvent.click(enabled)
    await waitFor(() => expect(enabled).toBeChecked())
    const second = await advanced(canvas, 'YggReborn')
    await expect(second.getByLabelText('Passkey')).toHaveValue('')
    await userEvent.click(second.getByRole('checkbox', { name: /Remove saved passkey/ }))
    await userEvent.click(second.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(enabled).toBeDisabled())
    await expect(enabled).not.toBeChecked()
    await expect(ygg.updateIndexer).toHaveBeenLastCalledWith(
      expect.objectContaining({ credentialChange: expect.objectContaining({ case: 'clearPasskey' }) }),
      expect.anything()
    )
  }}
>
  <Indexers client={ygg.client} />
</Story>

<Story
  name="Last resort clears and locks RSS"
  asChild
  tags={['!dev']}
  beforeEach={() => tier.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = await advanced(canvas, 'Knaben')
    const lastResort = dialog.getByRole('checkbox', { name: 'Last resort' })
    const rss = dialog.getByRole('checkbox', { name: 'RSS' })
    await expect(rss).toBeChecked()
    await userEvent.click(lastResort)
    await expect(rss).not.toBeChecked()
    await expect(rss).toBeDisabled()
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await expect(await within(canvas.getByRole('listitem', { name: 'Knaben' })).findByText('Last resort · RSS off')).toBeVisible()
    const reopen = await advanced(canvas, 'Knaben')
    await userEvent.click(reopen.getByRole('checkbox', { name: 'Last resort' }))
    await expect(reopen.getByRole('checkbox', { name: 'RSS' })).toBeEnabled()
    await expect(reopen.getByRole('checkbox', { name: 'RSS' })).not.toBeChecked()
    await userEvent.click(reopen.getByRole('button', { name: 'Save' }))
    await expect(await canvas.findByText('Regular · RSS off')).toBeVisible()
  }}
>
  <Indexers client={tier.client} />
</Story>

<Story
  name="Nyaa.si saves the published category choice"
  asChild
  tags={['!dev']}
  beforeEach={() => nyaa.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = await advanced(canvas, 'Nyaa.si')
    const category = dialog.getByRole('combobox', { name: 'Category' })
    await userEvent.selectOptions(category, 'Literature - Lossy')
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(nyaa.updateIndexer).toHaveBeenCalledWith(
        expect.objectContaining({
          settings: expect.objectContaining({ kind: { case: 'nyaa', value: expect.objectContaining({ category: '3_3' }) } }),
        }),
        expect.anything()
      )
    )
  }}
>
  <Indexers client={nyaa.client} />
</Story>

<Story
  name="Add, edit and remove Torznab feeds"
  asChild
  tags={['!dev']}
  beforeEach={() => torznab.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByRole('listitem', { name: 'Knaben' })
    const add = async (name: string, url: string) => {
      await userEvent.click(canvas.getByRole('button', { name: 'Add Torznab indexer' }))
      const dialog = within(await canvas.findByRole('dialog', { name: 'Add Torznab indexer' }))
      await userEvent.type(dialog.getByLabelText('Name'), name)
      await userEvent.type(dialog.getByLabelText('Torznab feed URL'), url)
      return dialog
    }
    const first = await add('One feed', 'https://one.example.invalid/feed')
    await expect(first.getByRole('button', { name: /^Movie categories/ })).toBeDisabled()
    await expect(first.getByRole('button', { name: /^Series categories/ })).toBeDisabled()
    const apiKey = first.getByLabelText('API key (optional)')
    await expect(apiKey).toHaveAttribute('type', 'password')
    await userEvent.type(apiKey, 'fixture-api-key')
    await userEvent.click(first.getByRole('button', { name: 'Load categories' }))
    const movies = first.getByRole('button', { name: /^Movie categories/ })
    await waitFor(() => expect(movies).toBeEnabled())
    await userEvent.click(movies)
    await userEvent.click(first.getByRole('button', { name: 'Movies' }))
    await userEvent.click(first.getByRole('button', { name: 'Movies / HD' }))
    await expect(first.getByRole('button', { name: 'Movies / HD' })).toHaveAttribute('aria-pressed', 'true')
    await userEvent.click(movies)
    await userEvent.click(first.getByRole('button', { name: 'Add indexer' }))
    const one = within(await canvas.findByRole('listitem', { name: 'One feed' }))
    await expect(one.getByRole('switch')).not.toBeChecked()
    await expect(torznab.createTorznabIndexer).toHaveBeenCalledWith(
      expect.objectContaining({
        apiKey: 'fixture-api-key',
        settings: expect.objectContaining({ url: 'https://one.example.invalid/feed', movieCategories: [2000, 2040] }),
      }),
      expect.anything()
    )

    const second = await add('Two feed', 'https://two.example.invalid/feed')
    await userEvent.click(second.getByRole('button', { name: 'Add indexer' }))
    await expect(within(await canvas.findByRole('listitem', { name: 'Two feed' })).getByRole('switch')).not.toBeChecked()
    const edit = await advanced(canvas, 'One feed')
    await waitFor(() => expect(edit.getByRole('button', { name: 'Movie categories 2 selected' })).toBeEnabled())
    await expect(edit.getByLabelText('API key (optional)')).toHaveValue('')
    const name = edit.getByLabelText('Name')
    torznab.updateIndexer.mockImplementationOnce(() => {
      throw new ConnectError('duplicate name', Code.AlreadyExists, undefined, [
        { desc: ErrorDetailSchema, value: { reason: 'indexer_name_taken', params: { name: 'Two feed' } } },
      ])
    })
    await userEvent.clear(name)
    await userEvent.type(name, 'Two feed')
    await userEvent.click(edit.getByRole('button', { name: 'Save' }))
    await expect(await edit.findByRole('alert')).toHaveTextContent('The indexer name “Two feed” is already in use.')
    await expect(name).toHaveValue('Two feed')
    await userEvent.clear(name)
    await userEvent.type(name, 'Renamed feed')
    await userEvent.click(edit.getByRole('button', { name: 'Save' }))
    const renamed = await advanced(canvas, 'Renamed feed')
    await userEvent.click(renamed.getByRole('button', { name: 'Remove' }))
    const confirm = within(await canvas.findByRole('dialog', { name: 'Remove Torznab indexer?' }))
    await userEvent.click(confirm.getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(canvas.queryByRole('listitem', { name: 'Renamed feed' })).toBeNull())
    await expect(canvas.getByRole('listitem', { name: 'Two feed' })).toBeVisible()
    await expect(canvas.getAllByRole('listitem')).toHaveLength(6)
  }}
>
  <Indexers client={torznab.client} />
</Story>

<Story
  name="A duplicate Torznab name is reported in French"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    duplicateName.reset()
    void setLocale('fr', { reload: false })
    return () => {
      void setLocale('en', { reload: false })
    }
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Ajouter un indexeur Torznab' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Ajouter un indexeur Torznab' }))
    await userEvent.type(dialog.getByLabelText('Nom'), 'Knaben')
    await userEvent.type(dialog.getByLabelText('URL du flux Torznab'), 'https://feed.example/api')
    duplicateName.createTorznabIndexer.mockRejectedValueOnce(
      new ConnectError('indexer name is already in use', Code.AlreadyExists, undefined, [
        { desc: ErrorDetailSchema, value: { reason: 'indexer_name_taken', params: { name: 'Knaben' } } },
      ])
    )
    await userEvent.click(dialog.getByRole('button', { name: 'Ajouter l’indexeur' }))
    await expect(await dialog.findByRole('alert')).toHaveTextContent('Le nom « Knaben » est déjà utilisé par un indexeur.')
  }}
>
  <Indexers client={duplicateName.client} />
</Story>

<Story
  name="Byparr is opt-in for each Torznab feed"
  asChild
  tags={['!dev']}
  beforeEach={() => byparr.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByRole('listitem', { name: 'Knaben' })
    await userEvent.click(canvas.getByRole('button', { name: 'Add Torznab indexer' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Add Torznab indexer' }))
    const solve = dialog.getByRole('checkbox', { name: /Solve challenges with Byparr/ })
    await expect(solve).not.toBeChecked()
    await waitFor(() => expect(dialog.getByText(/receives the feed URL with its API key/)).toBeVisible())
    await userEvent.type(dialog.getByLabelText('Name'), 'Guarded feed')
    await userEvent.type(dialog.getByLabelText('Torznab feed URL'), 'https://guarded.example.invalid/feed')
    await userEvent.click(dialog.getByRole('button', { name: 'Load categories' }))
    await waitFor(() =>
      expect(byparr.getTorznabCategories).toHaveBeenLastCalledWith(expect.objectContaining({ useByparr: false }), expect.anything())
    )
    await userEvent.click(solve)
    await userEvent.click(dialog.getByRole('button', { name: 'Load categories' }))
    await waitFor(() => expect(byparr.getTorznabCategories).toHaveBeenLastCalledWith(expect.objectContaining({ useByparr: true }), expect.anything()))
    await userEvent.click(dialog.getByRole('button', { name: 'Add indexer' }))
    await canvas.findByRole('listitem', { name: 'Guarded feed' })
    await expect(byparr.createTorznabIndexer).toHaveBeenCalledWith(
      expect.objectContaining({ settings: expect.objectContaining({ useByparr: true }) }),
      expect.anything()
    )
    const edit = await advanced(canvas, 'Guarded feed')
    const saved = edit.getByRole('checkbox', { name: /Solve challenges with Byparr/ })
    await expect(saved).toBeChecked()
    await userEvent.click(saved)
    await userEvent.click(edit.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(byparr.updateIndexer).toHaveBeenLastCalledWith(
        expect.objectContaining({
          settings: expect.objectContaining({ kind: expect.objectContaining({ value: expect.objectContaining({ useByparr: false }) }) }),
        }),
        expect.anything()
      )
    )
  }}
>
  <Indexers client={byparr.client} />
</Story>

<Story
  name="Saved category filters survive failed refreshes and a reverted URL"
  asChild
  tags={['!dev']}
  beforeEach={() => categoryRefresh.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    categoryRefresh.getTorznabCategories.mockRejectedValueOnce(new ConnectError('failed lookup', Code.Unavailable))
    const dialog = await advanced(canvas, 'Library feed')
    const movies = dialog.getByRole('button', { name: /^Movie categories/ })
    await waitFor(() => expect(dialog.getByText('Categories could not be loaded.')).toBeVisible())
    await expect(movies).toHaveAccessibleName('Movie categories 2 selected')
    const series = dialog.getByRole('button', { name: /^Series categories/ })
    await expect(series).toHaveAccessibleName('Series categories Saved category (5000)')
    const url = dialog.getByLabelText('Torznab feed URL')
    await userEvent.clear(url)
    await userEvent.type(url, 'https://new.example.invalid/feed')
    await userEvent.clear(url)
    await userEvent.type(url, 'https://old.example.invalid/feed')
    await waitFor(() => expect(movies).toBeEnabled())
    await expect(series).toHaveAccessibleName('Series categories TV')
    await expect(categoryRefresh.getTorznabCategories).toHaveBeenLastCalledWith(
      expect.objectContaining({ url: 'https://old.example.invalid/feed', credential: { case: 'savedIndexerId', value: 6 } }),
      expect.anything()
    )
    await userEvent.click(movies)
    await expect(dialog.getByRole('button', { name: 'Movies / HD' })).toHaveAttribute('aria-pressed', 'true')
    const unavailable = dialog.getByRole('button', { name: 'Unavailable category (2099)' })
    await expect(unavailable).toHaveAttribute('aria-pressed', 'true')
    await userEvent.click(unavailable)
    await userEvent.click(movies)
    categoryRefresh.getTorznabCategories.mockRejectedValueOnce(new ConnectError('failed lookup', Code.Unavailable))
    await userEvent.click(dialog.getByRole('button', { name: 'Load categories' }))
    await waitFor(() => expect(dialog.getByText('Categories could not be loaded.')).toBeVisible())
    await expect(movies).toHaveAccessibleName('Movie categories Movies / HD')
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(categoryRefresh.updateIndexer).toHaveBeenCalledWith(
        expect.objectContaining({
          credentialChange: { case: undefined },
          settings: expect.objectContaining({
            kind: { case: 'torznab', value: expect.objectContaining({ movieCategories: [2040], seriesCategories: [5000] }) },
          }),
        }),
        expect.anything()
      )
    )
  }}
>
  <Indexers client={categoryRefresh.client} />
</Story>

<Story
  name="Old category lookup cannot populate a changed URL"
  asChild
  tags={['!dev']}
  beforeEach={() => staleCategory.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const oldLookup = Promise.withResolvers<{ movies: { id: number; label: string }[]; series: [] }>()
    staleCategory.getTorznabCategories.mockImplementationOnce(() => oldLookup.promise)
    const dialog = await advanced(canvas, 'Library feed')
    await waitFor(() =>
      expect(staleCategory.getTorznabCategories).toHaveBeenNthCalledWith(
        1,
        expect.objectContaining({
          url: 'https://old.example.invalid/feed',
          credential: { case: 'savedIndexerId', value: 6 },
        }),
        expect.anything()
      )
    )
    const url = dialog.getByLabelText('Torznab feed URL')
    await userEvent.clear(url)
    await userEvent.type(url, 'https://new.example.invalid/feed')
    const movies = dialog.getByRole('button', { name: /^Movie categories/ })
    await expect(movies).toBeDisabled()
    await userEvent.click(dialog.getByRole('button', { name: 'Load categories' }))
    await waitFor(() => expect(movies).toBeEnabled())
    await expect(staleCategory.getTorznabCategories).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({
        url: 'https://new.example.invalid/feed',
        credential: { case: undefined },
      }),
      expect.anything()
    )
    oldLookup.resolve({ movies: [{ id: 2005, label: 'Old source' }], series: [] })
    await userEvent.click(movies)
    await waitFor(() => expect(dialog.getByRole('button', { name: 'Movies / HD' })).toBeVisible())
    await expect(dialog.queryByRole('button', { name: 'Old source' })).toBeNull()
    await userEvent.click(movies)
    await expect(movies).toHaveAccessibleName('Movie categories All categories')
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(staleCategory.updateIndexer).toHaveBeenCalledWith(
        expect.objectContaining({
          credentialChange: expect.objectContaining({ case: 'clearApiKey' }),
          settings: expect.objectContaining({
            kind: {
              case: 'torznab',
              value: expect.objectContaining({ url: 'https://new.example.invalid/feed', movieCategories: [], seriesCategories: [] }),
            },
          }),
        }),
        expect.anything()
      )
    )
  }}
>
  <Indexers client={staleCategory.client} />
</Story>

<Story
  name="Reopening ignores the previous draft lookup"
  asChild
  tags={['!dev']}
  beforeEach={() => staleDraft.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const oldLookup = Promise.withResolvers<{ movies: { id: number; label: string }[]; series: [] }>()
    staleDraft.getTorznabCategories.mockImplementationOnce(() => oldLookup.promise)
    const first = await advanced(canvas, 'Library feed')
    await waitFor(() => expect(staleDraft.getTorznabCategories).toHaveBeenCalledTimes(1))
    await userEvent.click(first.getByRole('button', { name: 'Cancel' }))
    const second = await advanced(canvas, 'Library feed')
    const movies = second.getByRole('button', { name: 'Movie categories 2 selected' })
    await waitFor(() => expect(movies).toBeEnabled())
    oldLookup.resolve({ movies: [{ id: 2040, label: 'Stale label' }], series: [] })
    await userEvent.click(movies)
    await waitFor(() => expect(second.getByRole('button', { name: 'Movies / HD' })).toBeVisible())
    await expect(second.queryByRole('button', { name: 'Stale label' })).toBeNull()
  }}
>
  <Indexers client={staleDraft.client} />
</Story>

<Story
  name="Public surface hides indexers"
  asChild
  tags={['!dev']}
  beforeEach={() => publicSurface.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Page not found' })).toBeVisible()
    await expect(canvas.queryByRole('link', { name: 'Indexers' })).toBeNull()
    await expect(publicSurface.listIndexers).not.toHaveBeenCalled()
  }}
>
  <AppShell currentPath="/settings/indexers" surface={Surface.PUBLIC}>
    <Indexers client={publicSurface.client} />
  </AppShell>
</Story>

<Story
  name="Issue focus and source note"
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const knaben = await canvas.findByRole('listitem', { name: 'Knaben' })
    await expect(await within(knaben).findByText('Indexer failed: server unreachable.')).toBeVisible()
    await expect(within(knaben).getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#10')
    await expect(knaben).toHaveFocus()
  }}
>
  <AppShell currentPath="/settings/indexers" surface={Surface.PRIVATE}>
    <Indexers {client} issues={issueClient} target="2" />
  </AppShell>
</Story>
