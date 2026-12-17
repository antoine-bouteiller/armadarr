<script module lang="ts">
  import type { MessageInitShape } from '@bufbuild/protobuf'
  import { createClient, createRouterTransport } from '@connectrpc/connect'
  import { phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import { toasts } from '@/components/ui/feedback/toast/toasts.svelte'
  import { SubtitleProvidersService } from '@/gen/armadarr/v1/subtitle_providers_pb'
  import type { CreateSubtitleProviderRequest, SubtitleProviderSchema, UpdateSubtitleProviderRequest } from '@/gen/armadarr/v1/subtitle_providers_pb'

  import SubtitleProviders from './subtitle-providers.svelte'

  const { Story } = defineMeta({ component: SubtitleProviders, parameters: { layout: 'padded' }, title: 'Settings/Subtitle Providers' })
  type Account = MessageInitShape<typeof SubtitleProviderSchema> & { testFailure?: string }

  let accounts: Account[] = []
  const create = fn(({ credentials, enabled, kind, name, priority, useHash }: CreateSubtitleProviderRequest) => {
    const provider = { enabled, hasCredentials: credentials !== undefined, id: accounts.length + 1, kind, name, priority, useHash }
    accounts.push(provider)
    return { provider }
  })
  const update = fn(({ credentials, enabled, id, name, priority, useHash }: UpdateSubtitleProviderRequest) => {
    const provider = accounts.find((account) => account.id === id)
    if (provider === undefined) {
      throw new Error('Unknown fixture account')
    }
    Object.assign(provider, {
      enabled: enabled ?? provider.enabled,
      hasCredentials: credentials === undefined ? provider.hasCredentials : true,
      name: name ?? provider.name,
      priority: priority ?? provider.priority,
      useHash: useHash ?? provider.useHash,
    })
    return { provider }
  })
  const client = createClient(
    SubtitleProvidersService,
    createRouterTransport((router) => {
      router.service(SubtitleProvidersService, {
        createSubtitleProvider: create,
        deleteSubtitleProvider: ({ id }) => {
          accounts = accounts.filter((account) => account.id !== id)
          return {}
        },
        listSubtitleProviders: () => ({ providers: accounts }),
        testSubtitleProvider: ({ id }) => {
          const provider = accounts.find((account) => account.id === id)
          if (provider === undefined) {
            throw new Error('Unknown fixture account')
          }
          if (provider.testFailure) {
            return { attempted: true, failure: provider.testFailure }
          }
          if (provider.kind === 'opensubtitlescom' && !provider.hasCredentials) {
            return { attempted: false, failure: 'invalid_response' }
          }
          const calls = (provider.stats?.[0]?.calls ?? 0n) + 1n
          provider.stats = [1, 7, 30, 90].map((days, index) => ({ calls: calls + BigInt(index), days, failures: 0n }))
          return { attempted: true }
        },
        updateSubtitleProvider: update,
      })
    })
  )
</script>

<Story
  asChild
  beforeEach={() => {
    accounts = []
  }}
  name="No accounts"
>
  <SubtitleProviders {client} />
  <Toaster />
</Story>

<Story
  asChild
  beforeEach={() => {
    accounts = [
      {
        enabled: true,
        hasCredentials: true,
        id: 1,
        kind: 'opensubtitlescom',
        name: 'Movies',
        priority: 1,
        stats: [
          { calls: 2n, days: 1 },
          { calls: 8n, days: 7 },
          { calls: 32n, days: 30, failures: 1n },
          { calls: 57n, days: 90, failures: 1n },
        ],
        useHash: true,
      },
      { enabled: false, id: 2, kind: 'gestdown', name: 'Series', priority: 2 },
    ]
  }}
  globals={phone}
  name="Configured accounts on a phone"
>
  <SubtitleProviders {client} />
  <Toaster />
</Story>

<Story
  name="Account tests distinguish missing credentials from provider rejection"
  asChild
  beforeEach={() => {
    accounts = [
      { id: 1, kind: 'opensubtitlescom', name: 'Pending', priority: 1 },
      { hasCredentials: true, id: 2, kind: 'opensubtitlescom', name: 'Movies', priority: 2, testFailure: 'unauthorized' },
    ]
    toasts.splice(0)
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Test Pending' }))
    await waitFor(() => expect(canvas.getByText('Test of Pending failed: No credentials saved')).toBeVisible())
    await userEvent.click(canvas.getByRole('button', { name: 'Test Movies' }))
    await waitFor(() => expect(canvas.getByText('Test of Movies failed: Unauthorized')).toBeVisible())
  }}
>
  <SubtitleProviders {client} />
  <Toaster />
</Story>

<Story
  name="Saved accounts can be tested and edited without returning credentials"
  tags={['!dev']}
  asChild
  beforeEach={() => {
    accounts = []
    create.mockClear()
    update.mockClear()
    toasts.splice(0)
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByText('No provider account')).toBeVisible()
    const add = async () => {
      await userEvent.click(canvas.getByRole('button', { name: 'Add account' }))
      return within(await canvas.findByRole('dialog', { name: 'Add provider account' }))
    }
    const first = await add()
    await userEvent.type(first.getByLabelText('Name'), 'Film account')
    const key = first.getByLabelText('API key')
    const password = first.getByLabelText('Password')
    await expect(key).toHaveAttribute('type', 'password')
    await expect(password).toHaveAttribute('type', 'password')
    await userEvent.type(key, 'fixture-key')
    await userEvent.type(first.getByLabelText('Username'), 'fixture-user')
    await userEvent.type(password, 'fixture-password')
    await expect(first.getByRole('checkbox', { name: /^Enabled/ })).not.toBeChecked()
    await expect(first.getByText(/test.*while it’s disabled/i)).toBeVisible()
    await userEvent.click(first.getByRole('button', { name: 'Add account' }))
    const film = within(await canvas.findByRole('listitem', { name: 'Film account' }))
    await expect(create).toHaveBeenCalledWith(
      expect.objectContaining({
        credentials: expect.objectContaining({ apiKey: 'fixture-key', password: 'fixture-password', username: 'fixture-user' }),
        enabled: false,
        kind: 'opensubtitlescom',
        useHash: true,
      }),
      expect.anything()
    )
    await userEvent.click(film.getByRole('button', { name: 'Test Film account' }))
    await waitFor(() => expect(canvas.getByText('Test of Film account succeeded.')).toBeVisible())
    for (const [period, count] of [
      ['1 day', '1'],
      ['7 days', '2'],
      ['30 days', '3'],
      ['90 days', '4'],
    ]) {
      const label = await film.findByText(period, { selector: 'dt' })
      await expect(label.nextElementSibling).toHaveTextContent(new RegExp(`^${count}$`))
    }
    await expect(canvas.getByText(/scheduled searches.*only English/i)).toBeVisible()
    await userEvent.click(film.getByRole('button', { name: 'Enable Film account' }))
    await expect(await film.findByText('Enabled')).toBeVisible()
    await userEvent.click(film.getByRole('button', { name: 'Edit Film account' }))
    const edit = within(await canvas.findByRole('dialog', { name: 'Edit Film account' }))
    for (const label of ['API key', 'Username', 'Password']) await expect(edit.getByLabelText(label)).toHaveValue('')
    const priority = edit.getByRole('spinbutton', { name: 'Priority' })
    await userEvent.clear(priority)
    await userEvent.type(priority, '4')
    await userEvent.click(edit.getByRole('button', { name: 'Save' }))
    await expect(await film.findByText(/Priority 4/)).toBeVisible()
    await expect(update.mock.lastCall?.[0]).toMatchObject({ id: 1, priority: 4 })
    await expect(update.mock.lastCall?.[0].credentials).toBeUndefined()
    await userEvent.click(film.getByRole('button', { name: 'Test Film account' }))
    await waitFor(() => expect(film.getByText('90 days', { selector: 'dt' }).nextElementSibling).toHaveTextContent(/^5$/))

    const second = await add()
    await userEvent.selectOptions(second.getByRole('combobox', { name: 'Provider' }), 'Subvault')
    await expect(second.queryByLabelText('API key')).toBeNull()
    await userEvent.type(second.getByLabelText('Name'), 'Series account')
    await userEvent.click(second.getByRole('button', { name: 'Add account' }))
    const series = within(await canvas.findByRole('listitem', { name: 'Series account' }))
    await expect(series.getByText('Subvault')).toBeVisible()
    await expect(create.mock.lastCall?.[0]).toMatchObject({ kind: 'gestdown', useHash: false })
    await expect(create.mock.lastCall?.[0].credentials).toBeUndefined()
    await userEvent.click(series.getByRole('button', { name: 'Edit Series account' }))
    await userEvent.click(within(await canvas.findByRole('dialog', { name: 'Edit Series account' })).getByRole('button', { name: 'Delete' }))
    await userEvent.click(within(await canvas.findByRole('dialog', { name: 'Delete Series account?' })).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(canvas.queryByRole('listitem', { name: 'Series account' })).toBeNull())
  }}
>
  <SubtitleProviders {client} />
  <Toaster />
</Story>
