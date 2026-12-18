<script module lang="ts">
  import { create } from '@bufbuild/protobuf'
  import { timestampFromDate } from '@bufbuild/protobuf/wkt'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import { IssueService } from '@/gen/armadarr/v1/issues_pb'
  import {
    SubtitleProviderFailure,
    SubtitleProviderKind,
    SubtitleProviderSchema,
    SubtitleProvidersService,
  } from '@/gen/armadarr/v1/subtitle_providers_pb'
  import type { UpdateSubtitleProviderRequest } from '@/gen/armadarr/v1/subtitle_providers_pb'

  import SubtitleProviders from './subtitle-providers.svelte'

  const { Story } = defineMeta({ component: SubtitleProviders, parameters: { layout: 'padded' }, title: 'Settings/Subtitle Providers' })
  const builtIns = [
    create(SubtitleProviderSchema, {
      id: 1,
      kind: SubtitleProviderKind.OPEN_SUBTITLES_COM,
      name: 'OpenSubtitles.com',
      settings: { kind: { case: 'openSubtitlesCom', value: { useHash: true } } },
    }),
    create(SubtitleProviderSchema, { id: 2, kind: SubtitleProviderKind.GESTDOWN, name: 'Subvault' }),
  ]
  const stats = new Map([
    [1, { downloads: 0n, failures: 0n, meanResponse: { nanos: 200_000_000 }, searches: 1n }],
    [7, { downloads: 1n, failures: 0n, meanResponse: { nanos: 350_000_000 }, searches: 1n }],
    [30, { downloads: 1n, failures: 1n, meanResponse: { nanos: 350_000_000 }, searches: 1n }],
    [90, { downloads: 1n, failures: 1n, meanResponse: { seconds: 1n }, searches: 2n }],
  ])
  const stub = (seed = builtIns, failure = SubtitleProviderFailure.UNSPECIFIED) => {
    let providers = [...seed]
    const find = (id: number) => {
      const provider = providers.find((row) => row.id === id)
      if (!provider) {
        throw new ConnectError('Unknown fixture provider', Code.NotFound)
      }
      return provider
    }
    const update = fn(({ id, credentialChange, enabled, settings }: UpdateSubtitleProviderRequest) => {
      const previous = find(id)
      const change = credentialChange.case
      const username = credentialChange.case === 'credentials' ? credentialChange.value.username : previous.username
      const provider = create(SubtitleProviderSchema, {
        ...previous,
        enabled: change === 'clearCredentials' ? false : (enabled ?? previous.enabled),
        hasCredentials: change === 'credentials' || (previous.hasCredentials && change !== 'clearCredentials'),
        settings: settings ?? previous.settings,
        username: change === 'clearCredentials' ? '' : username,
      })
      providers = providers.map((row) => (row.id === id ? provider : row))
      return { provider }
    })
    const client = createClient(
      SubtitleProvidersService,
      createRouterTransport((router) => {
        router.service(SubtitleProvidersService, {
          getSubtitleProviderStats: ({ days }) => ({ stats: [{ ...stats.get(days), providerId: 2 }] }),
          listSubtitleProviders: () => ({ providers }),
          testSubtitleProvider: ({ id }) => {
            const provider = find(id)
            if (provider.kind === SubtitleProviderKind.OPEN_SUBTITLES_COM && !provider.hasCredentials) {
              throw new ConnectError('Credentials required', Code.FailedPrecondition)
            }
            return { elapsed: { nanos: 410_000_000 }, failure }
          },
          updateSubtitleProvider: update,
        })
      })
    )
    return {
      client,
      reset: () => {
        providers = [...seed]
        update.mockClear()
      },
      update,
    }
  }
  const credentials = stub()
  const timed = stub(builtIns, SubtitleProviderFailure.UNAUTHORIZED)
  const backoffUntil = new Date(Date.now() + 10 * 60 * 1000)
  const quotaUntil = new Date(Date.now() + 24 * 60 * 60 * 1000)
  const health = stub([
    create(SubtitleProviderSchema, {
      ...builtIns[0],
      backoffUntil: timestampFromDate(backoffUntil),
      enabled: true,
      hasCredentials: true,
      quotaUntil: timestampFromDate(quotaUntil),
    }),
    create(SubtitleProviderSchema, { ...builtIns[1], enabled: true }),
  ])
  const issues = createClient(
    IssueService,
    createRouterTransport((router) => {
      router.service(IssueService, {
        listIssues: () => ({
          issues: [
            {
              id: 10,
              params: { failure: 'unreachable', name: 'Subvault' },
              reason: 'subtitle_provider_failing',
              scope: 'provider/2',
              source: 'subtitles.providers',
            },
          ],
        }),
      })
    })
  )
  const advanced = async (canvas: ReturnType<typeof within>) => {
    await userEvent.click(canvas.getByRole('button', { name: 'Advanced settings for OpenSubtitles.com' }))
    return within(await canvas.findByRole('dialog', { name: 'OpenSubtitles.com advanced settings' }))
  }
</script>

<Story
  asChild
  globals={phone}
  name="Statistics periods and test result"
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = within(await canvas.findByRole('listitem', { name: 'Subvault' }))
    const stat = (label: string) => row.getByText(label, { selector: 'dt' }).nextElementSibling
    for (const [period, mean, searches, downloads, failures] of [
      ['7 days', '350 ms', '1', '1', '0'],
      ['1 day', '200 ms', '1', '0', '0'],
      ['30 days', '350 ms', '1', '1', '1'],
      ['90 days', '1.00 s', '2', '1', '1'],
    ]) {
      await userEvent.click(canvas.getByRole('button', { name: period }))
      await expect(await row.findByText(mean)).toBeVisible()
      await expect(stat('Searches')).toHaveTextContent(new RegExp(`^${searches}$`))
      await expect(stat('Downloads')).toHaveTextContent(new RegExp(`^${downloads}$`))
      await expect(stat('Failures')).toHaveTextContent(new RegExp(`^${failures}$`))
    }
    await userEvent.click(row.getByRole('button', { name: 'Test Subvault' }))
    await expect(await row.findByRole('status')).toHaveTextContent('Unauthorized · 410 ms')
  }}
>
  <SubtitleProviders client={timed.client} />
</Story>

<Story
  asChild
  name="Backoff, quota and scoped issue"
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const openSubtitles = within(await canvas.findByRole('listitem', { name: 'OpenSubtitles.com' }))
    await expect(openSubtitles.getByText('In backoff')).toBeVisible()
    await expect(openSubtitles.getByText('Quota reached')).toBeVisible()
    await expect(openSubtitles.getByText(backoffUntil.toLocaleTimeString())).toHaveAttribute('datetime', backoffUntil.toISOString())
    await expect(openSubtitles.getByText(quotaUntil.toLocaleTimeString())).toHaveAttribute('datetime', quotaUntil.toISOString())
    const subvault = within(canvas.getByRole('listitem', { name: 'Subvault' }))
    await expect(await subvault.findByText('Needs attention')).toBeVisible()
    await expect(subvault.getByText('Subvault failed: server unreachable.')).toBeVisible()
    await expect(subvault.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#10')
    await expect(subvault.queryByRole('link', { name: 'Open provider' })).toBeNull()
  }}
>
  <SubtitleProviders client={health.client} {issues} />
</Story>

<Story
  asChild
  beforeEach={() => credentials.reset()}
  name="Built-in providers and write-only credentials"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const provider = within(await canvas.findByRole('listitem', { name: 'OpenSubtitles.com' }))
    await expect(canvas.getAllByRole('listitem')).toEqual([
      canvas.getByRole('listitem', { name: 'OpenSubtitles.com' }),
      canvas.getByRole('listitem', { name: 'Subvault' }),
    ])
    const enabled = provider.getByRole('switch', { name: 'OpenSubtitles.com enabled' })
    const test = provider.getByRole('button', { name: 'Test OpenSubtitles.com' })
    await expect(enabled).not.toBeChecked()
    await expect(enabled).toBeDisabled()
    await expect(test).toBeDisabled()
    await expect(provider.getByText('Credentials required')).toBeVisible()
    await expect(canvas.getByRole('switch', { name: 'Subvault enabled' })).not.toBeChecked()
    await expect(canvas.queryByRole('button', { name: /Add/ })).toBeNull()

    const first = await advanced(canvas)
    await expect(first.queryByRole('button', { name: 'Delete' })).toBeNull()
    await expect(first.queryByLabelText('Name', { exact: true })).toBeNull()
    await expect(first.queryByLabelText('Priority')).toBeNull()
    const key = first.getByLabelText('API key')
    const password = first.getByLabelText('Password')
    await expect(key).toHaveAttribute('type', 'password')
    await expect(password).toHaveAttribute('type', 'password')
    await userEvent.type(key, 'fixture-key')
    await userEvent.type(first.getByLabelText('Username'), 'fixture-user')
    await userEvent.type(password, 'fixture-password')
    await userEvent.click(first.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(enabled).toBeEnabled())
    await expect(enabled).not.toBeChecked()
    await expect(credentials.update.mock.lastCall?.[0]).toMatchObject({
      credentialChange: { case: 'credentials', value: { apiKey: 'fixture-key', password: 'fixture-password', username: 'fixture-user' } },
      id: 1,
    })
    await expect(credentials.update.mock.lastCall?.[0].enabled).toBeUndefined()
    await userEvent.click(enabled)
    await waitFor(() => expect(enabled).toBeChecked())
    await userEvent.click(test)
    await expect(await provider.findByRole('status')).toHaveTextContent('Test succeeded · 410 ms')

    const second = await advanced(canvas)
    for (const label of ['API key', 'Password']) await expect(second.getByLabelText(label)).toHaveValue('')
    await expect(second.getByLabelText('Username')).toHaveValue('fixture-user')
    await userEvent.click(second.getByRole('checkbox', { name: /Match by file hash/ }))
    await userEvent.click(second.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(credentials.update.mock.lastCall?.[0]).toMatchObject({
      credentialChange: { case: undefined },
      settings: { kind: { case: 'openSubtitlesCom', value: { useHash: false } } },
    })
    const third = await advanced(canvas)
    await expect(third.getByRole('checkbox', { name: /Match by file hash/ })).not.toBeChecked()
    await expect(third.getByRole('checkbox', { name: /Anonymous/ })).not.toBeChecked()
    await userEvent.click(third.getByRole('checkbox', { name: /Anonymous/ }))
    await expect(third.queryByLabelText('Username')).toBeNull()
    await expect(third.queryByLabelText('Password')).toBeNull()
    await userEvent.click(third.getByRole('button', { name: 'Save' }))
    await expect(await third.findByText('To use the provider anonymously, enter the API key.')).toBeVisible()
    await userEvent.type(third.getByLabelText('API key'), 'fixture-anonymous-key')
    await userEvent.click(third.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(credentials.update.mock.lastCall?.[0]).toMatchObject({
      credentialChange: { case: 'credentials', value: { apiKey: 'fixture-anonymous-key', password: '', username: '' } },
    })
    await expect(enabled).toBeChecked()

    const fourth = await advanced(canvas)
    await expect(fourth.getByRole('checkbox', { name: /Anonymous/ })).toBeChecked()
    await expect(fourth.queryByRole('checkbox', { name: /credentials/ })).toBeNull()
    await userEvent.click(fourth.getByRole('button', { name: 'Clear credentials' }))
    await waitFor(() => expect(enabled).toBeDisabled())
    await expect(enabled).not.toBeChecked()
    await expect(canvas.queryByRole('dialog')).toBeNull()
    await expect(credentials.update.mock.lastCall?.[0]).toMatchObject({ credentialChange: { case: 'clearCredentials' } })
  }}
>
  <SubtitleProviders client={credentials.client} />
</Story>

<Story
  asChild
  name="Focused provider"
  play={async ({ canvasElement }) => {
    await expect(await within(canvasElement).findByRole('listitem', { name: 'Subvault' })).toHaveFocus()
  }}
>
  <SubtitleProviders client={health.client} target="2" />
</Story>
