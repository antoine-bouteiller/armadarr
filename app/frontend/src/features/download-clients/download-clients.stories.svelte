<script module lang="ts">
  import { page } from '$app/state'
  import { create } from '@bufbuild/protobuf'
  import type { MessageInitShape } from '@bufbuild/protobuf'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { desktop, phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import {
    ClientQueueSchema,
    ConnectionStatus,
    DownloadClientSchema,
    DownloadClientService,
    DownloadQueueService,
    QbittorrentSettingsSchema,
  } from '@/gen/armadarr/v1/download_clients_pb'
  import type { ClientQueue, DownloadClient, UpdateClientRequest, WatchQueueResponseSchema } from '@/gen/armadarr/v1/download_clients_pb'
  import { IssueSchema, IssueService } from '@/gen/armadarr/v1/issues_pb'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import SettingsLayout from '@/routes/settings/+layout.svelte'

  import DownloadClientsPanel from './download-clients-panel.svelte'

  const { Story } = defineMeta({ component: DownloadClientsPanel, parameters: { layout: 'padded' }, title: 'Download Clients/Settings' })

  interface ClientFields {
    enabled?: boolean
    hasPassword?: boolean
    id: number
    name: string
    url: string
    username?: string
  }

  const downloadClientFixture = ({ enabled = true, hasPassword = false, id, name, url, username = '' }: ClientFields) =>
    create(DownloadClientSchema, { enabled, id, name, settings: { case: 'qbittorrent', value: { hasPassword, url, username } } })

  const queueFixture = (clientId: number, status: ConnectionStatus, error = '') => create(ClientQueueSchema, { clientId, state: { error, status } })

  const credentialsError = 'stored credentials cannot be decrypted, enter them again'
  const credentialsLost = `Seedbox is misconfigured: ${credentialsError}`
  const queueError = 'stream-only details'
  const seedboxIssue = create(IssueSchema, {
    dismissedAt: { seconds: 1_781_524_800n },
    id: 7,
    params: { error: credentialsError, name: 'Seedbox' },
    reason: 'client_misconfigured',
    scope: '7',
    source: 'downloads.poller',
    subject: '7',
  })

  const seedbox = downloadClientFixture({ hasPassword: true, id: 7, name: 'Seedbox', url: 'http://10.0.0.12:8080', username: 'admin' })
  const nas = downloadClientFixture({
    enabled: false,
    hasPassword: true,
    id: 9,
    name: 'NAS',
    url: 'http://nas.local:8080',
    username: 'admin',
  })
  const localhost = downloadClientFixture({ id: 10, name: 'Localhost', url: 'http://localhost:8080' })

  type QueueMessage = MessageInitShape<typeof WatchQueueResponseSchema>

  interface Seed {
    clients: readonly DownloadClient[]
    issues?: readonly Issue[]
    /** What the first `WatchQueue` message reports. */
    queues?: readonly ClientQueue[]
  }

  const withHasPassword = (client: DownloadClient, keep?: DownloadClient) => {
    const settings = client.settings.case === 'qbittorrent' ? client.settings.value : undefined
    const kept = keep?.settings.case === 'qbittorrent' && keep.settings.value.hasPassword
    return create(DownloadClientSchema, {
      ...client,
      settings: {
        case: 'qbittorrent',
        value: create(QbittorrentSettingsSchema, {
          hasPassword: settings?.password !== undefined || kept,
          movieCategory: settings?.movieCategory,
          seriesCategory: settings?.seriesCategory,
          url: settings?.url ?? '',
          username: settings?.username ?? '',
        }),
      },
    })
  }

  /**
   * The generated download services over a router transport, with a client store that behaves like the server's:
   * names are unique, `has_password` follows the passwords written, and a missing password keeps the stored one.
   * `emit` sends one more `WatchQueue` message to every open stream.
   */
  const stubDownloads = ({ clients: initial, issues: initialIssues = [], queues = [] }: Seed) => {
    let stored = [...initial]
    let reported = [...initialIssues]
    const lastID = Math.max(0, ...initial.map(({ id }) => id))
    let created = lastID
    const listeners = new Set<(message: QueueMessage) => void>()

    const emit = (message: QueueMessage) => {
      for (const listener of listeners) {
        listener(message)
      }
    }

    const listClients = fn(async () => ({ clients: stored.toSorted((first, second) => first.name.localeCompare(second.name)) }))
    const createClientRpc = fn(async ({ client }: { client?: DownloadClient }) => {
      if (client === undefined || stored.some((existing) => existing.name === client.name)) {
        throw new ConnectError('name taken', Code.AlreadyExists)
      }
      created += 1
      const next = withHasPassword(create(DownloadClientSchema, { ...client, id: created }))
      stored = [...stored, next]
      return { client: next }
    })
    const updateClient = fn(async ({ client }: { client?: DownloadClient }) => {
      const current = stored.find((existing) => existing.id === client?.id)
      if (client === undefined || current === undefined) {
        throw new ConnectError('download client not found', Code.NotFound)
      }
      const next = withHasPassword(client, current)
      stored = stored.map((existing) => (existing === current ? next : existing))
      return { client: next }
    })
    const deleteClient = fn(async ({ clientId }: { clientId: number }) => {
      stored = stored.filter((existing) => existing.id !== clientId)
      emit({ event: { case: 'clientRemoved', value: { clientId } } })
      return {}
    })

    const setDefaultClient = fn(async ({ clientId }: { clientId: number }) => {
      stored = stored.map((client) => create(DownloadClientSchema, { ...client, isDefault: client.id === clientId }))
      return {}
    })

    const transport = createRouterTransport(({ service }) => {
      service(IssueService, {
        listIssues: ({ includeDismissed }) => ({ issues: includeDismissed ? reported : reported.filter((issue) => !issue.dismissedAt) }),
      })
      service(DownloadClientService, { createClient: createClientRpc, deleteClient, listClients, setDefaultClient, updateClient })
      service(DownloadQueueService, {
        async *watchQueue(_request, { signal }) {
          yield { event: { case: 'snapshot', value: { queues: [...queues] } } }
          const inbox: QueueMessage[] = []
          let arrival = Promise.withResolvers<void>()
          signal.addEventListener('abort', () => arrival.resolve(), { once: true })
          const listener = (message: QueueMessage) => {
            inbox.push(message)
            arrival.resolve()
          }
          listeners.add(listener)
          try {
            while (!signal.aborted) {
              const next = inbox.shift()
              if (next === undefined) {
                arrival = Promise.withResolvers<void>()
                // eslint-disable-next-line no-await-in-loop -- the stream waits for its next message
                await arrival.promise
              } else {
                yield next
              }
            }
          } finally {
            listeners.delete(listener)
          }
        },
      })
    })

    return {
      clients: createClient(DownloadClientService, transport),
      createClient: createClientRpc,
      deleteClient,
      emit,
      issues: createClient(IssueService, transport),
      listClients,
      queue: createClient(DownloadQueueService, transport),
      /** Back to the seeded clients, for a story that runs again. */
      reset() {
        stored = [...initial]
        reported = [...initialIssues]
        created = lastID
        for (const mock of [listClients, createClientRpc, updateClient, deleteClient, setDefaultClient]) {
          mock.mockClear()
        }
      },
      setIssues(issues: Issue[]) {
        reported = issues
      },
      updateClient,
    }
  }

  /** The colour a design token resolves to, as the browser reports it for `property`. */
  const tokenColor = (token: string, property: 'background-color' | 'color') => {
    const probe = document.createElement('span')
    probe.style.setProperty(property, `var(${token})`)
    document.body.append(probe)
    const resolved = getComputedStyle(probe).getPropertyValue(property)
    probe.remove()
    return resolved
  }

  /** The dialog called `name`, once its opening animation has made it visible. */
  const openedDialog = async (canvas: ReturnType<typeof within>, name: string) => {
    const dialog = await canvas.findByRole('dialog', { name })
    await waitFor(() => expect(dialog).toBeVisible())
    return dialog
  }

  const seeded = () =>
    stubDownloads({ clients: [seedbox, nas], issues: [seedboxIssue], queues: [queueFixture(7, ConnectionStatus.UNREACHABLE, queueError)] })

  const overview = seeded()
  const listing = stubDownloads({
    clients: [seedbox, nas, localhost],
    issues: [seedboxIssue],
    queues: [queueFixture(7, ConnectionStatus.UNREACHABLE, queueError), queueFixture(10, ConnectionStatus.CONNECTED)],
  })
  const empty = stubDownloads({ clients: [] })
  const untouched = seeded()
  const invalidLink = seeded()
  const retyped = seeded()
  const added = stubDownloads({ clients: [seedbox] })
  const destination = stubDownloads({ clients: [create(DownloadClientSchema, { ...seedbox, isDefault: true }), localhost, nas] })
  const taken = seeded()
  const removal = seeded()
  const removalFailure = seeded()
  const connecting = stubDownloads({ clients: [] })
  const remote = downloadClientFixture({
    hasPassword: true,
    id: 11,
    name: 'Remote',
    url: 'https://qbittorrent.seedbox.example.org:8080',
    username: 'admin',
  })
  const narrow = stubDownloads({
    clients: [seedbox, nas, remote],
    issues: [seedboxIssue],
    queues: [queueFixture(7, ConnectionStatus.UNREACHABLE, queueError)],
  })
  const lateFailure = seeded()
  const lateSuccess = seeded()
  const lateDelete = seeded()

  const rowOf = (canvas: ReturnType<typeof within>, name: string) => {
    const row = canvas.getByRole('button', { name: `Edit ${name}` }).closest('li')
    if (row === null) {
      throw new Error(`no row for ${name}`)
    }
    return within(row)
  }

  const passwordOf = (request: UpdateClientRequest) =>
    request.client?.settings.case === 'qbittorrent' ? request.client.settings.value.password : undefined

  const settle = () => new Promise<void>((resolve) => setTimeout(resolve, 100))

  const closed = (canvas: ReturnType<typeof within>) => waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())

  const screenOverview = seeded()
  const screenWide = seeded()
  const screenNarrow = seeded()
  const screenHidden = seeded()
  const screenEmpty = stubDownloads({ clients: [] })

  const area = '/settings/download-clients'
  const atEdit = (id: string) => {
    page.url = new URL(`${area}?edit=${id}`, location.origin)
  }
  const noEditDialog = async ({ canvasElement }: { canvasElement: HTMLElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByRole('button', { name: 'Edit Seedbox' })
    await expect(canvas.queryByRole('dialog')).toBeNull()
  }
  const fullscreen = { layout: 'fullscreen' }
  const atArea = () => {
    page.url = new URL(area, location.origin)
  }

  const boxOf = (element: HTMLElement) => element.getBoundingClientRect()
</script>

<Story name="Overview" asChild beforeEach={() => overview.reset()}>
  <DownloadClientsPanel clients={overview.clients} issues={overview.issues} queue={overview.queue} />
</Story>

<Story
  name="List"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => listing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const seedboxRow = await waitFor(() => {
      const row = rowOf(canvas, 'Seedbox')
      expect(row.getByText('Unreachable')).toBeVisible()
      return row
    })
    await expect(seedboxRow.getByText('qBittorrent')).toBeVisible()
    await expect(seedboxRow.getByText('http://10.0.0.12:8080')).toBeVisible()
    await expect(seedboxRow.getByText('admin · password stored')).toBeVisible()
    await expect(await seedboxRow.findByText(credentialsLost)).toBeVisible()
    await expect(seedboxRow.queryByText(queueError)).toBeNull()
    await expect(seedboxRow.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#7')
    await expect(seedboxRow.queryByRole('link', { name: 'Edit client' })).toBeNull()
    await expect(rowOf(canvas, 'NAS').getByText('Disabled')).toBeVisible()
    await expect(rowOf(canvas, 'NAS').queryByText(credentialsLost)).toBeNull()
    const local = rowOf(canvas, 'Localhost')
    await expect(local.getByText('Connected')).toBeVisible()
    await expect(local.getByText('http://localhost:8080')).toBeVisible()
    await expect(local.getByText('no login')).toBeVisible()

    const identity = seedboxRow.getByText('Seedbox').getBoundingClientRect()
    const status = seedboxRow.getByText('Unreachable').getBoundingClientRect()
    await expect(status.left).toBeGreaterThan(identity.right)
  }}
>
  <DownloadClientsPanel clients={listing.clients} issues={listing.issues} queue={listing.queue} />
</Story>

<Story
  name="Narrow list"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={() => narrow.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(window.innerWidth).toBe(widthOf('phone'))
    const row = await waitFor(() => {
      const found = rowOf(canvas, 'Seedbox')
      expect(found.getByText('Unreachable')).toBeVisible()
      return found
    })
    const name = row.getByText('Seedbox').getBoundingClientRect()
    // The label's parent is the status itself, whose dot leads the label.
    const status = (row.getByText('Unreachable').parentElement ?? document.body).getBoundingClientRect()
    const edit = row.getByRole('button', { name: 'Edit Seedbox' }).getBoundingClientRect()
    await expect(status.left).toBeCloseTo(name.left, 0)
    await expect(status.top).toBeGreaterThanOrEqual(name.bottom)
    await expect(edit.top).toBeLessThan(status.top)
    await expect(edit.right).toBeLessThanOrEqual(window.innerWidth)
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)
    const remoteRow = rowOf(canvas, 'Remote')
    const urlText = remoteRow.getByText('https://qbittorrent.seedbox.example.org:8080')
    await expect(urlText.getBoundingClientRect().height).toBeLessThan(1.5 * parseFloat(getComputedStyle(urlText).lineHeight))
  }}
>
  <DownloadClientsPanel clients={narrow.clients} issues={narrow.issues} queue={narrow.queue} />
</Story>

<Story
  name="Empty"
  asChild
  tags={['!dev']}
  beforeEach={() => empty.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'No download client' })).toBeVisible()
    const add = canvas.getByRole('button', { name: 'Add client' })
    await expect(canvas.getAllByRole('button', { name: 'Add client' })).toHaveLength(1)
    await userEvent.click(add)
    await openedDialog(canvas, 'Add download client')
  }}
>
  <DownloadClientsPanel clients={empty.clients} issues={empty.issues} queue={empty.queue} />
</Story>

<Story
  name="Editing without a new password"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    untouched.reset()
    atEdit('7')
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = within(await openedDialog(canvas, 'Edit Seedbox'))
    await expect(dialog.getByRole('textbox', { name: 'Name' })).toHaveValue('Seedbox')
    await expect(dialog.getByRole('textbox', { name: 'qBittorrent WebUI URL' })).toHaveValue('http://10.0.0.12:8080')
    await expect(dialog.getByRole('textbox', { name: 'Username' })).toHaveValue('admin')
    const password = dialog.getByLabelText('Password')
    await expect(password).toHaveAttribute('type', 'password')
    await expect(password).toHaveValue('')
    await expect(password).toHaveAttribute('placeholder', 'Stored · leave empty to keep it')
    await expect(dialog.getByRole('checkbox', { name: /^Enabled/ })).toBeChecked()

    await userEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(untouched.updateClient).toHaveBeenCalledTimes(1))
    const [request] = untouched.updateClient.mock.calls[0] ?? []
    await expect(request?.client?.id).toBe(7)
    await expect(request === undefined ? 'missing' : passwordOf(request as UpdateClientRequest)).toBeUndefined()
    await closed(canvas)
    await waitFor(() => expect(untouched.listClients).toHaveBeenCalledTimes(2))
  }}
>
  <DownloadClientsPanel clients={untouched.clients} issues={untouched.issues} queue={untouched.queue} />
</Story>

<Story
  name="Malformed client edit link"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    invalidLink.reset()
    atEdit('abc')
  }}
  play={noEditDialog}
>
  <DownloadClientsPanel clients={invalidLink.clients} issues={invalidLink.issues} queue={invalidLink.queue} />
</Story>

<Story
  name="Unknown client edit link"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    invalidLink.reset()
    atEdit('8')
  }}
  play={noEditDialog}
>
  <DownloadClientsPanel clients={invalidLink.clients} issues={invalidLink.issues} queue={invalidLink.queue} />
</Story>

<Story
  name="Editing with a new password"
  asChild
  tags={['!dev']}
  beforeEach={() => retyped.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Edit Seedbox' }))
    const dialog = within(await openedDialog(canvas, 'Edit Seedbox'))
    await userEvent.type(dialog.getByLabelText('Password'), 'hunter2')
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(retyped.updateClient).toHaveBeenCalledTimes(1))
    const [request] = retyped.updateClient.mock.calls[0] ?? []
    await expect(request === undefined ? 'missing' : passwordOf(request as UpdateClientRequest)).toBe('hunter2')
    await closed(canvas)

    await userEvent.click(await canvas.findByRole('button', { name: 'Edit Seedbox' }))
    const reopened = within(await openedDialog(canvas, 'Edit Seedbox'))
    await expect(reopened.getByLabelText('Password')).toHaveValue('')
  }}
>
  <DownloadClientsPanel clients={retyped.clients} issues={retyped.issues} queue={retyped.queue} />
</Story>

<Story
  name="Adding a client"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => added.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Add client' }))
    const dialog = within(await openedDialog(canvas, 'Add download client'))
    const save = dialog.getByRole('button', { name: 'Add client' })
    await expect(dialog.getByRole('checkbox', { name: /^Enabled/ })).toBeChecked()
    await expect(dialog.queryByRole('button', { name: 'Delete' })).toBeNull()
    await expect(dialog.getByLabelText('Password')).toHaveAttribute('placeholder', '')
    await expect(dialog.getByRole('textbox', { name: 'Movie category' })).toHaveValue('movies')
    await expect(dialog.getByRole('textbox', { name: 'Series category' })).toHaveValue('tv')
    await expect(save).toBeDisabled()

    const username = dialog.getByRole('textbox', { name: 'Username' }).getBoundingClientRect()
    const password = dialog.getByLabelText('Password').getBoundingClientRect()
    await expect(password.left).toBeGreaterThan(username.right)

    await userEvent.type(dialog.getByRole('textbox', { name: 'Name' }), 'Home')
    await expect(save).toBeDisabled()
    const url = dialog.getByRole('textbox', { name: 'qBittorrent WebUI URL' })
    await userEvent.type(url, 'localhost:8080')
    await expect(save).toBeDisabled()
    await userEvent.clear(url)
    await userEvent.type(url, 'ftp://home:8080')
    await expect(save).toBeDisabled()
    await userEvent.clear(url)
    await userEvent.type(url, 'https://home:8080')
    await expect(save).toBeEnabled()
    await userEvent.clear(dialog.getByRole('textbox', { name: 'Name' }))
    await expect(save).toBeDisabled()
    await userEvent.type(dialog.getByRole('textbox', { name: 'Name' }), 'Home')

    await userEvent.click(save)
    await waitFor(() => expect(added.createClient).toHaveBeenCalledTimes(1))
    const [request] = added.createClient.mock.calls[0] ?? []
    const created = request?.client
    await expect(created?.name).toBe('Home')
    await expect(created?.enabled).toBe(true)
    const settings = created?.settings.case === 'qbittorrent' ? created.settings.value : undefined
    await expect(settings).toMatchObject({ url: 'https://home:8080', username: '' })
    await expect(settings?.password).toBeUndefined()
    await closed(canvas)
    await expect(await canvas.findByRole('button', { name: 'Edit Home' })).toBeVisible()
  }}
>
  <DownloadClientsPanel clients={added.clients} issues={added.issues} queue={added.queue} />
</Story>

<Story
  name="Grab destination"
  asChild
  tags={['!dev']}
  beforeEach={() => destination.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByText('Grabs go to Seedbox. Movies: movies. Series: tv.')).toBeVisible()
    await expect(rowOf(canvas, 'Seedbox').getByText('Default')).toBeVisible()
    await expect(rowOf(canvas, 'NAS').queryByRole('button', { name: 'Make default' })).toBeNull()

    await userEvent.click(canvas.getByRole('button', { name: 'Edit Localhost' }))
    const dialog = within(await openedDialog(canvas, 'Edit Localhost'))
    const category = dialog.getByRole('textbox', { name: 'Movie category' })
    await userEvent.clear(category)
    await userEvent.type(category, '  films  ')
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await closed(canvas)
    const [saved] = destination.updateClient.mock.calls.at(-1) ?? []
    await expect(saved?.client?.settings.value).toMatchObject({ movieCategory: 'films', seriesCategory: 'tv' })

    await userEvent.click(rowOf(canvas, 'Localhost').getByRole('button', { name: 'Make default' }))
    await expect(await canvas.findByText('Grabs go to Localhost. Movies: films. Series: tv.')).toBeVisible()
    await expect(rowOf(canvas, 'Localhost').getByText('Default')).toBeVisible()
    await expect(rowOf(canvas, 'Seedbox').queryByText('Default')).toBeNull()
  }}
>
  <DownloadClientsPanel clients={destination.clients} issues={destination.issues} queue={destination.queue} />
</Story>

<Story
  name="Name already used"
  asChild
  tags={['!dev']}
  beforeEach={() => taken.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Add client' }))
    const dialog = within(await openedDialog(canvas, 'Add download client'))
    await userEvent.type(dialog.getByRole('textbox', { name: 'Name' }), 'NAS')
    await userEvent.type(dialog.getByRole('textbox', { name: 'qBittorrent WebUI URL' }), 'http://other:8080')
    await userEvent.type(dialog.getByLabelText('Password'), 'hunter2')
    await userEvent.click(dialog.getByRole('button', { name: 'Add client' }))

    const alert = await dialog.findByRole('alert')
    await expect(alert).toHaveTextContent('name taken')
    await expect(alert).not.toHaveTextContent('already_exists')
    await expect(getComputedStyle(alert).color).toBe(tokenColor('--fail', 'color'))
    await expect(canvas.getByRole('dialog', { name: 'Add download client' })).toBeVisible()
    await expect(dialog.getByRole('textbox', { name: 'Name' })).toHaveValue('NAS')
    await expect(dialog.getByRole('textbox', { name: 'qBittorrent WebUI URL' })).toHaveValue('http://other:8080')
    await expect(dialog.getByLabelText('Password')).toHaveValue('hunter2')
    await expect(dialog.getByRole('button', { name: 'Add client' })).toBeEnabled()
    await expect(taken.createClient).toHaveBeenCalledTimes(1)
  }}
>
  <DownloadClientsPanel clients={taken.clients} issues={taken.issues} queue={taken.queue} />
</Story>

<Story
  name="Deleting a client"
  asChild
  tags={['!dev']}
  beforeEach={() => removal.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Edit NAS' }))
    const edit = within(await openedDialog(canvas, 'Edit NAS'))
    await userEvent.click(edit.getByRole('button', { name: 'Delete' }))

    const confirm = within(await openedDialog(canvas, 'Delete NAS?'))
    await expect(confirm.getByText(/Torrents and files on the client are kept\./)).toBeVisible()
    await userEvent.click(confirm.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(canvas.queryByRole('dialog', { name: 'Delete NAS?' })).toBeNull())
    await expect(canvas.getByRole('dialog', { name: 'Edit NAS' })).toBeVisible()
    await expect(removal.deleteClient).not.toHaveBeenCalled()

    await userEvent.click(edit.getByRole('button', { name: 'Delete' }))
    const again = within(await openedDialog(canvas, 'Delete NAS?'))
    await userEvent.click(again.getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(removal.deleteClient).toHaveBeenCalledTimes(1))
    await expect(removal.deleteClient.mock.calls[0]?.[0]?.clientId).toBe(9)
    await closed(canvas)
    await waitFor(() => expect(canvas.queryByRole('button', { name: 'Edit NAS' })).toBeNull())
    await expect(canvas.getByRole('button', { name: 'Edit Seedbox' })).toBeVisible()
  }}
>
  <DownloadClientsPanel clients={removal.clients} issues={removal.issues} queue={removal.queue} />
</Story>

<Story
  name="Delete failing"
  asChild
  tags={['!dev']}
  beforeEach={() => removalFailure.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    removalFailure.deleteClient.mockImplementationOnce(() => {
      throw new ConnectError('client busy', Code.Unavailable)
    })
    await userEvent.click(await canvas.findByRole('button', { name: 'Edit NAS' }))
    await userEvent.click(within(await openedDialog(canvas, 'Edit NAS')).getByRole('button', { name: 'Delete' }))
    const confirm = within(await openedDialog(canvas, 'Delete NAS?'))
    await userEvent.click(confirm.getByRole('button', { name: 'Delete' }))
    await expect(await confirm.findByRole('alert')).toHaveTextContent('client busy')
    await expect(canvas.getByRole('dialog', { name: 'Delete NAS?' })).toBeVisible()
    await expect(canvas.getByRole('dialog', { name: 'Edit NAS' })).toBeVisible()
  }}
>
  <DownloadClientsPanel clients={removalFailure.clients} issues={removalFailure.issues} queue={removalFailure.queue} />
</Story>

<Story
  name="Connection check after a save"
  asChild
  tags={['!dev']}
  beforeEach={() => connecting.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByRole('heading', { name: 'No download client' })
    await userEvent.click(canvas.getByRole('button', { name: 'Add client' }))
    const dialog = within(await openedDialog(canvas, 'Add download client'))
    await userEvent.type(dialog.getByRole('textbox', { name: 'Name' }), 'Home')
    await userEvent.type(dialog.getByRole('textbox', { name: 'qBittorrent WebUI URL' }), 'http://home:8080')
    await userEvent.click(dialog.getByRole('button', { name: 'Add client' }))
    await closed(canvas)

    const row = await waitFor(() => {
      const found = rowOf(canvas, 'Home')
      expect(found.getByText('Connecting')).toBeVisible()
      return found
    })
    connecting.emit({
      event: {
        case: 'clientStateChanged',
        value: { clientId: 1, state: { status: ConnectionStatus.UNREACHABLE, error: 'connection refused' } },
      },
    })
    await waitFor(() => expect(row.getByText('Unreachable')).toBeVisible())
    await expect(row.queryByText('connection refused')).toBeNull()
    connecting.setIssues([
      create(IssueSchema, {
        id: 1,
        params: { name: 'Home', error: 'still unreachable' },
        reason: 'client_unreachable',
        scope: '1',
        source: 'downloads.poller',
        subject: '1',
      }),
    ])
    connecting.emit({
      event: { case: 'clientStateChanged', value: { clientId: 1, state: { status: ConnectionStatus.UNREACHABLE, error: 'timed out' } } },
    })
    await expect(await row.findByText('Home is unreachable: still unreachable')).toBeVisible()
    connecting.setIssues([])
    connecting.emit({ event: { case: 'clientStateChanged', value: { clientId: 1, state: { status: ConnectionStatus.CONNECTED } } } })
    await waitFor(() => expect(row.getByText('Connected')).toBeVisible())
    await waitFor(() => expect(row.queryByText('Home is unreachable: still unreachable')).toBeNull())
  }}
>
  <DownloadClientsPanel clients={connecting.clients} issues={connecting.issues} queue={connecting.queue} />
</Story>

<Story
  name="Late failure after reopening"
  asChild
  tags={['!dev']}
  beforeEach={() => lateFailure.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const answer = Promise.withResolvers<{ client: DownloadClient }>()
    lateFailure.updateClient.mockImplementationOnce(() => answer.promise)
    await userEvent.click(await canvas.findByRole('button', { name: 'Edit Seedbox' }))
    const first = within(await openedDialog(canvas, 'Edit Seedbox'))
    await userEvent.click(first.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(lateFailure.updateClient).toHaveBeenCalledTimes(1))
    await userEvent.click(first.getByRole('button', { name: 'Close' }))
    await closed(canvas)

    await userEvent.click(canvas.getByRole('button', { name: 'Edit NAS' }))
    const second = within(await openedDialog(canvas, 'Edit NAS'))
    answer.reject(new ConnectError('late failure', Code.Unavailable))
    await settle()
    await expect(second.queryByRole('alert')).toBeNull()
    await expect(second.getByRole('button', { name: 'Save' })).toBeEnabled()
    await expect(canvas.getByRole('dialog', { name: 'Edit NAS' })).toBeVisible()
  }}
>
  <DownloadClientsPanel clients={lateFailure.clients} issues={lateFailure.issues} queue={lateFailure.queue} />
</Story>

<Story
  name="Late success after reopening"
  asChild
  tags={['!dev']}
  beforeEach={() => lateSuccess.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const answer = Promise.withResolvers<{ client: DownloadClient }>()
    lateSuccess.updateClient.mockImplementationOnce(() => answer.promise)
    await userEvent.click(await canvas.findByRole('button', { name: 'Edit Seedbox' }))
    const first = within(await openedDialog(canvas, 'Edit Seedbox'))
    await userEvent.click(first.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(lateSuccess.updateClient).toHaveBeenCalledTimes(1))
    await userEvent.click(first.getByRole('button', { name: 'Close' }))
    await closed(canvas)

    await userEvent.click(canvas.getByRole('button', { name: 'Edit NAS' }))
    await openedDialog(canvas, 'Edit NAS')
    answer.resolve({ client: seedbox })
    await waitFor(() => expect(lateSuccess.listClients).toHaveBeenCalledTimes(2))
    await settle()
    await expect(canvas.getByRole('dialog', { name: 'Edit NAS' })).toBeVisible()
  }}
>
  <DownloadClientsPanel clients={lateSuccess.clients} issues={lateSuccess.issues} queue={lateSuccess.queue} />
</Story>

<Story
  name="Late delete answer after reopening"
  asChild
  tags={['!dev']}
  beforeEach={() => lateDelete.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const answer = Promise.withResolvers<Record<string, never>>()
    lateDelete.deleteClient.mockImplementationOnce(() => answer.promise)
    await userEvent.click(await canvas.findByRole('button', { name: 'Edit NAS' }))
    await userEvent.click(within(await openedDialog(canvas, 'Edit NAS')).getByRole('button', { name: 'Delete' }))
    const confirm = within(await openedDialog(canvas, 'Delete NAS?'))
    await userEvent.click(confirm.getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(lateDelete.deleteClient).toHaveBeenCalledTimes(1))
    await userEvent.click(confirm.getByRole('button', { name: 'Cancel' }))
    await userEvent.click(within(await openedDialog(canvas, 'Edit NAS')).getByRole('button', { name: 'Close' }))
    await closed(canvas)

    await userEvent.click(canvas.getByRole('button', { name: 'Edit Seedbox' }))
    await openedDialog(canvas, 'Edit Seedbox')
    answer.resolve({})
    await waitFor(() => expect(lateDelete.listClients).toHaveBeenCalledTimes(2))
    await settle()
    await expect(canvas.getByRole('dialog', { name: 'Edit Seedbox' })).toBeVisible()
  }}
>
  <DownloadClientsPanel clients={lateDelete.clients} issues={lateDelete.issues} queue={lateDelete.queue} />
</Story>

<Story
  name="Screen overview"
  asChild
  parameters={fullscreen}
  beforeEach={() => {
    screenOverview.reset()
    atArea()
  }}
>
  <AppShell currentPath={area} surface={Surface.PRIVATE}>
    <SettingsLayout
      ><DownloadClientsPanel clients={screenOverview.clients} issues={screenOverview.issues} queue={screenOverview.queue} /></SettingsLayout
    >
  </AppShell>
</Story>

<Story
  name="Screen on desktop"
  asChild
  tags={['!dev']}
  globals={desktop}
  parameters={fullscreen}
  beforeEach={() => {
    screenWide.reset()
    atArea()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(window.innerWidth).toBe(widthOf('desktop'))
    const sidebar = within(await canvas.findByRole('complementary'))
    await expect(sidebar.getByRole('link', { name: 'Settings' })).toHaveAttribute('aria-current', 'page')
    await expect(sidebar.getByRole('link', { name: 'Downloads' })).not.toHaveAttribute('aria-current')

    const menu = canvas.getByRole('navigation', { name: 'Settings' })
    const current = within(menu).getByRole('link', { name: 'Download clients' })
    await expect(within(menu).getByRole('link', { name: 'Tasks' })).toHaveAttribute('href', '/settings/tasks')
    await expect(current).toHaveAttribute('aria-current', 'page')
    await expect(current).toHaveAttribute('href', area)
    await expect(getComputedStyle(current).backgroundColor).toBe(tokenColor('--surface-1', 'background-color'))

    const panel = canvas.getByRole('region', { name: 'Download clients' })
    const content = canvas.getByRole('main')
    const inset = Number.parseFloat(getComputedStyle(content).paddingRight)
    await expect(boxOf(menu).width).toBe(200)
    await expect(boxOf(panel).left - boxOf(menu).right).toBeCloseTo(24, 0)
    await expect(boxOf(panel).top).toBeCloseTo(boxOf(menu).top, 0)
    await expect(boxOf(panel).right).toBeCloseTo(boxOf(content).right - inset, 0)

    const seedboxRow = await waitFor(() => {
      const row = within(panel).getByRole('button', { name: 'Edit Seedbox' }).closest('li')
      expect(row).not.toBeNull()
      return within(row as HTMLElement)
    })
    await expect(await seedboxRow.findByText(credentialsLost)).toBeVisible()
    await expect(await seedboxRow.findByText('Unreachable')).toBeVisible()
    const nasRow = within(within(panel).getByRole('button', { name: 'Edit NAS' }).closest('li') as HTMLElement)
    await expect(nasRow.getByText('Disabled')).toBeVisible()
  }}
>
  <AppShell currentPath={area} surface={Surface.PRIVATE}>
    <SettingsLayout><DownloadClientsPanel clients={screenWide.clients} issues={screenWide.issues} queue={screenWide.queue} /></SettingsLayout>
  </AppShell>
</Story>

<Story
  name="Screen on phone"
  asChild
  tags={['!dev']}
  globals={phone}
  parameters={fullscreen}
  beforeEach={() => {
    screenNarrow.reset()
    atArea()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(window.innerWidth).toBe(widthOf('phone'))
    const tabBar = within(await canvas.findByRole('navigation', { name: 'Main' }))
    await expect(tabBar.getByRole('button', { name: 'More' })).toHaveAttribute('aria-current', 'page')

    const menu = canvas.getByRole('navigation', { name: 'Settings' })
    await expect(within(menu).getByRole('link', { name: 'Download clients' })).toHaveAttribute('aria-current', 'page')
    const panel = canvas.getByRole('region', { name: 'Download clients' })
    const content = canvas.getByRole('main')
    const style = getComputedStyle(content)
    await expect(boxOf(menu).bottom).toBeLessThanOrEqual(boxOf(panel).top)
    await expect(boxOf(panel).left).toBeCloseTo(boxOf(content).left + Number.parseFloat(style.paddingLeft), 0)
    await expect(boxOf(panel).width).toBeCloseTo(
      boxOf(content).width - Number.parseFloat(style.paddingLeft) - Number.parseFloat(style.paddingRight),
      0
    )
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)
  }}
>
  <AppShell currentPath={area} surface={Surface.PRIVATE}>
    <SettingsLayout><DownloadClientsPanel clients={screenNarrow.clients} issues={screenNarrow.issues} queue={screenNarrow.queue} /></SettingsLayout>
  </AppShell>
</Story>

<Story
  name="Screen without a client"
  asChild
  tags={['!dev']}
  globals={desktop}
  parameters={fullscreen}
  beforeEach={() => {
    screenEmpty.reset()
    atArea()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const panel = within(await canvas.findByRole('region', { name: 'Download clients' }))
    await expect(await panel.findByRole('heading', { name: 'No download client' })).toBeVisible()
    await userEvent.click(panel.getByRole('button', { name: 'Add client' }))
    await openedDialog(canvas, 'Add download client')
  }}
>
  <AppShell currentPath={area} surface={Surface.PRIVATE}>
    <SettingsLayout><DownloadClientsPanel clients={screenEmpty.clients} issues={screenEmpty.issues} queue={screenEmpty.queue} /></SettingsLayout>
  </AppShell>
</Story>

<Story
  name="Screen on the public surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => screenHidden.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Page not found' })).toBeVisible()
    await expect(canvas.getByText('Nothing lives at /settings.')).toBeVisible()
    await expect(canvas.queryByRole('navigation', { name: 'Settings' })).toBeNull()
    await expect(canvas.queryByRole('link', { name: 'Settings' })).toBeNull()
    await expect(screenHidden.listClients).not.toHaveBeenCalled()
  }}
>
  <AppShell currentPath="/settings" surface={Surface.PUBLIC}>
    <SettingsLayout><DownloadClientsPanel clients={screenHidden.clients} issues={screenHidden.issues} queue={screenHidden.queue} /></SettingsLayout>
  </AppShell>
</Story>
