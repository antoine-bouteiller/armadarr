<script module lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import { stubRequestList } from '@storybook-helpers/request-list-stub'
  import type { StoredRequest } from '@storybook-helpers/request-list-stub'
  import RequestsShell from '@storybook-helpers/requests-shell.svelte'
  import { desktop, phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import { toasts } from '@/components/ui/feedback/toast/toasts.svelte'
  import { LibraryAvailability, LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import { RequestStatus } from '@/gen/armadarr/v1/requests_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'

  import Requests from './requests.svelte'

  const { Story } = defineMeta({ component: Requests, parameters: { layout: 'fullscreen' }, title: 'Features/Requests/Requests' })

  const minute = 60_000
  const hour = 60 * minute
  const day = 24 * hour

  const { APPROVED, DECLINED, PENDING } = RequestStatus
  const owner = 'owner@github'

  // The requests of the mockup: three wait, three are decided, and the admin made the last one.
  const mockup: readonly StoredRequest[] = [
    {
      asked: 2 * day,
      id: 1,
      kind: LibraryMediaKind.MOVIE,
      name: 'Mickey 17',
      requester: 'lea@example.com',
      status: PENDING,
      tmdbId: 696_506,
      year: 2025,
    },
    {
      asked: 5 * hour,
      id: 2,
      inLibrary: true,
      kind: LibraryMediaKind.SERIES,
      name: 'The Last of Us',
      requester: 'hugo@example.com',
      seasons: [2],
      status: PENDING,
      tmdbId: 100_088,
      year: 2023,
    },
    {
      asked: 40 * minute,
      id: 3,
      kind: LibraryMediaKind.MOVIE,
      name: 'Wicked',
      requester: 'hugo@example.com',
      status: PENDING,
      tmdbId: 402_431,
      year: 2024,
    },
    {
      asked: 9 * day,
      availability: LibraryAvailability.PARTIAL,
      decided: 8 * day,
      decidedBy: owner,
      id: 4,
      inLibrary: true,
      kind: LibraryMediaKind.SERIES,
      name: 'Silo',
      requester: 'lea@example.com',
      seasons: [3],
      status: APPROVED,
      tmdbId: 125_988,
      year: 2023,
    },
    {
      asked: 6 * day,
      availability: LibraryAvailability.MISSING,
      decided: 6 * day,
      decidedBy: '',
      id: 5,
      inLibrary: true,
      kind: LibraryMediaKind.MOVIE,
      name: 'The Holdovers',
      requester: 'nina@example.com',
      status: APPROVED,
      tmdbId: 840_430,
      year: 2023,
    },
    {
      asked: 4 * day,
      decided: 3 * day,
      decidedBy: owner,
      id: 6,
      kind: LibraryMediaKind.SERIES,
      name: 'The Penguin',
      requester: 'lea@example.com',
      seasons: [1],
      status: DECLINED,
      tmdbId: 194_764,
      year: 2024,
    },
    {
      asked: 20 * day,
      availability: LibraryAvailability.MISSING,
      decided: 20 * day,
      decidedBy: owner,
      id: 7,
      inLibrary: true,
      kind: LibraryMediaKind.MOVIE,
      name: 'Oppenheimer',
      requester: owner,
      status: APPROVED,
      tmdbId: 872_585,
      year: 2023,
    },
  ]
  const decided = mockup.filter((request) => request.status !== PENDING)

  // The admin opens the page with the defaults on the second folder and the second profile, so a prefilled dialog proves they were read.
  const defaults = { movie: { qualityProfileId: 2, rootFolderId: 2 }, series: { qualityProfileId: 2, rootFolderId: 4 } }

  const admin = stubRequestList({ defaults, requests: mockup })
  const approval = stubRequestList({ defaults, requests: mockup })
  const library = stubRequestList({ defaults, requests: mockup })
  const decline = stubRequestList({ defaults, requests: mockup })
  const answered = stubRequestList({ defaults, requests: decided })
  const lea = stubRequestList({ me: 'lea@example.com', requests: mockup })
  const withdrawing = stubRequestList({ me: 'lea@example.com', requests: mockup })
  const failedRefresh = stubRequestList({ me: 'lea@example.com', requests: mockup })
  const staleAction = stubRequestList({ me: 'lea@example.com', requests: mockup })
  const failedPlacement = stubRequestList({ defaults, requests: mockup })
  const failedApproval = stubRequestList({ defaults, requests: mockup })
  const heldApproval = stubRequestList({ defaults, requests: mockup })
  const noMetadata = stubRequestList({ defaults, requests: mockup.slice(0, 1).map((request) => ({ ...request, name: '  ' })) })
  const nothing = stubRequestList({ me: 'lea@example.com', requests: [] })
  let reads = 0
  const failing = stubRequestList({
    listRequests: () => {
      reads += 1
      if (reads === 1) {
        throw new Error('the server is busy')
      }
    },
    requests: mockup,
  })

  type Stub = ReturnType<typeof stubRequestList>

  // A toast outlives its story for a few seconds, so each story starts without one.
  const reset = (stub: Stub) => () => {
    stub.reset()
    toasts.splice(0)
  }

  /** The requests a server handler received, oldest first. */
  const received = (handler: { mock: { calls: readonly (readonly unknown[])[] } }) => handler.mock.calls.map(([request]) => request)

  const rowOf = (canvas: ReturnType<typeof within>, name: string) => {
    const row = canvas.getByRole('link', { name }).closest('li')
    if (row === null) {
      throw new Error(`no row for ${name}`)
    }
    return within(row)
  }

  const names = (canvas: ReturnType<typeof within>) =>
    canvas.getAllByRole('listitem').map((item: HTMLElement) => within(item).getByRole('link').textContent)

  /** The dialog fades in, so its content is read once it shows. */
  const dialogOf = async (canvas: ReturnType<typeof within>, name: string) => {
    const dialog = await canvas.findByRole('dialog', { name })
    await waitFor(() => expect(dialog).toBeVisible())
    return within(dialog)
  }
</script>

{#snippet screen(stub: Stub, surface: Surface)}
  <RequestsShell {stub} {surface} />
{/snippet}

<Story name="Private" asChild globals={desktop} beforeEach={reset(admin)}>
  {@render screen(admin, Surface.PRIVATE)}
</Story>

<Story name="Public" asChild globals={desktop} beforeEach={reset(lea)}>
  {@render screen(lea, Surface.PUBLIC)}
</Story>

<Story name="Public on a phone" asChild globals={phone} beforeEach={reset(lea)}>
  {@render screen(lea, Surface.PUBLIC)}
</Story>

<Story
  name="Private surface opens on Pending"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(admin)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { level: 1, name: 'Requests' })).toBeVisible()
    await expect(await canvas.findByRole('button', { name: 'Pending 3' })).toHaveAttribute('aria-pressed', 'true')
    await expect(canvas.getByRole('button', { name: 'Approved 3' })).toHaveAttribute('aria-pressed', 'false')
    await expect(canvas.getByRole('button', { name: 'Declined 1' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'All 7' })).toBeVisible()

    // The three requests that wait, newest first, each naming its requester.
    const list = within(canvas.getByRole('list'))
    await expect(names(list)).toEqual(['Wicked', 'The Last of Us', 'Mickey 17'])
    await expect(rowOf(list, 'Wicked').getByText('hugo@example.com · 40 min ago')).toBeVisible()
    await expect(rowOf(list, 'The Last of Us').getByText('hugo@example.com · 5 h ago')).toBeVisible()
    await expect(rowOf(list, 'The Last of Us').getByText('Series · 2023 · Season 2')).toBeVisible()
    await expect(rowOf(list, 'Mickey 17').getByText('lea@example.com · 2 d ago')).toBeVisible()
    await expect(rowOf(list, 'Mickey 17').getByText('Pending')).toBeVisible()
    await expect(canvas.getByText('Everyone’s requests, newest first.')).toBeVisible()
    await expect(canvas.queryByRole('button', { name: 'Withdraw' })).toBeNull()

    // The navigation entry counts the requests that wait.
    const sidebar = within(canvas.getByRole('complementary'))
    await expect(await sidebar.findByRole('link', { name: 'Requests 3' })).toHaveAttribute('aria-current', 'page')
    await expect(admin.listRequests).toHaveBeenCalled()
    await expect(admin.listMyRequests).not.toHaveBeenCalled()
  }}
>
  {@render screen(admin, Surface.PRIVATE)}
</Story>

<Story
  name="Private count in the phone's More menu"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={reset(admin)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('button', { name: 'Pending 3' })).toBeVisible()
    await userEvent.click(within(canvas.getByRole('navigation', { name: 'Main' })).getByRole('button', { name: 'More' }))
    const more = within(await canvas.findByRole('dialog', { name: 'More' }))
    await expect(await more.findByRole('link', { name: 'Requests 3' })).toHaveAttribute('aria-current', 'page')
  }}
>
  {@render screen(admin, Surface.PRIVATE)}
</Story>

<Story
  name="Tabs list requests by status"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(admin)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'All 7' }))
    await expect(names(within(canvas.getByRole('list')))).toEqual([
      'Wicked',
      'The Last of Us',
      'Mickey 17',
      'The Penguin',
      'The Holdovers',
      'Silo',
      'Oppenheimer',
    ])

    await userEvent.click(canvas.getByRole('button', { name: 'Approved 3' }))
    const approved = within(canvas.getByRole('list'))
    await expect(names(approved)).toEqual(['The Holdovers', 'Silo', 'Oppenheimer'])
    // An approved title shows what the library holds of it, and who decided.
    await expect(rowOf(approved, 'Silo').getByText('Partial')).toBeVisible()
    await expect(rowOf(approved, 'The Holdovers').getByText('Missing')).toBeVisible()
    await expect(rowOf(approved, 'Silo').getByText('lea@example.com · 9 d ago · Approved by owner@github · 8 d ago')).toBeVisible()
    await expect(rowOf(approved, 'The Holdovers').getByText('nina@example.com · 6 d ago · Approved automatically')).toBeVisible()
    await expect(rowOf(approved, 'Oppenheimer').getByText('owner@github · 20 d ago · Approved on submit')).toBeVisible()
    await expect(approved.queryByRole('button')).toBeNull()

    await userEvent.click(canvas.getByRole('button', { name: 'Declined 1' }))
    const declined = within(canvas.getByRole('list'))
    await expect(names(declined)).toEqual(['The Penguin'])
    await expect(declined.getByText('Declined', { selector: '.label' })).toBeVisible()
    await expect(declined.getByText('Series · 2024 · Season 1')).toBeVisible()
  }}
>
  {@render screen(admin, Surface.PRIVATE)}
</Story>

<Story
  name="Rows link to the title page"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(admin)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('link', { name: 'Mickey 17' })).toHaveAttribute('href', '/movie/696506')
    await expect(canvas.getByRole('link', { name: 'The Last of Us' })).toHaveAttribute('href', '/tv/100088')
  }}
>
  {@render screen(admin, Surface.PRIVATE)}
</Story>

<Story
  name="Approving a title outside the library"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(approval)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(within(await canvas.findByRole('list')), 'Mickey 17')
    await userEvent.click(row.getByRole('button', { name: 'Approve' }))
    const dialog = await dialogOf(canvas, 'Approve Mickey 17')
    await expect(dialog.getByText('Requested by lea@example.com. Approving adds it to the library.')).toBeVisible()
    await expect(received(approval.getPlacement)).toMatchObject([{ kind: LibraryMediaKind.MOVIE, tmdbId: 696_506 }])

    // The dialog starts with the add defaults, on the second folder and the second profile.
    await expect(dialog.getByLabelText('Root folder')).toHaveDisplayValue('/mnt/usb/movies')
    await waitFor(() => expect(dialog.getByLabelText('Quality profile')).toHaveDisplayValue('UHD - 2160p'))
    await expect(dialog.queryByRole('option', { name: '/mnt/usb/series' })).toBeNull()

    await userEvent.selectOptions(dialog.getByLabelText('Root folder'), '/mnt/media/library/movies')
    await userEvent.click(dialog.getByRole('button', { name: 'Approve' }))

    await waitFor(() => expect(approval.approveRequest).toHaveBeenCalledTimes(1))
    await expect(received(approval.approveRequest)).toMatchObject([{ id: 1, qualityProfileId: 2, rootFolderId: 1 }])
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(await canvas.findAllByText('Approved Mickey 17. It is in the library now.')).not.toHaveLength(0)

    // The request leaves Pending, and the count follows.
    await waitFor(() => expect(canvas.queryByRole('link', { name: 'Mickey 17' })).toBeNull())
    await expect(canvas.getByRole('button', { name: 'Pending 2' })).toBeVisible()
    await expect(await within(canvas.getByRole('complementary')).findByRole('link', { name: 'Requests 2' })).toBeVisible()
  }}
>
  {@render screen(approval, Surface.PRIVATE)}
</Story>

<Story
  name="Approving a library title"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(library)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(within(await canvas.findByRole('list')), 'The Last of Us')
    await userEvent.click(row.getByRole('button', { name: 'Approve' }))

    // No dialog asks for a folder or a profile: the title keeps its own.
    await waitFor(() => expect(library.approveRequest).toHaveBeenCalledTimes(1))
    await expect(received(library.approveRequest)).toMatchObject([{ id: 2, qualityProfileId: 0, rootFolderId: 0 }])
    await expect(canvas.queryByRole('dialog')).toBeNull()
    await expect(library.getPlacement).not.toHaveBeenCalled()
    await expect(await canvas.findAllByText('Approved The Last of Us season 2. It is wanted now.')).not.toHaveLength(0)
    await expect(await canvas.findByRole('button', { name: 'Pending 2' })).toBeVisible()
  }}
>
  {@render screen(library, Surface.PRIVATE)}
</Story>

<Story
  name="Declining a request"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(decline)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(within(await canvas.findByRole('list')), 'Wicked')
    await userEvent.click(row.getByRole('button', { name: 'Decline' }))

    await waitFor(() => expect(decline.declineRequest).toHaveBeenCalledTimes(1))
    await expect(received(decline.declineRequest)).toMatchObject([{ id: 3 }])
    await expect(decline.approveRequest).not.toHaveBeenCalled()
    await expect(await canvas.findAllByText('Declined Wicked. hugo@example.com can request it again.')).not.toHaveLength(0)
    await waitFor(() => expect(canvas.queryByRole('link', { name: 'Wicked' })).toBeNull())
    await expect(canvas.getByRole('button', { name: 'Declined 2' })).toBeVisible()
  }}
>
  {@render screen(decline, Surface.PRIVATE)}
</Story>

<Story
  name="Nothing waits"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(answered)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    // With every request decided the list opens on All, and no navigation entry counts.
    await expect(await canvas.findByRole('button', { name: 'All 4' })).toHaveAttribute('aria-pressed', 'true')
    await expect(canvas.getByRole('button', { name: 'Pending 0' })).toHaveAttribute('aria-pressed', 'false')
    await expect(canvas.getAllByRole('listitem')).toHaveLength(4)
    await expect(within(canvas.getByRole('complementary')).getByRole('link', { name: 'Requests' })).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Pending 0' }))
    await expect(canvas.getByRole('heading', { name: 'Nothing to approve' })).toBeVisible()
    await expect(canvas.getByText('Requests from Discover and search land here.')).toBeVisible()
  }}
>
  {@render screen(answered, Surface.PRIVATE)}
</Story>

<Story
  name="Requests could not be listed"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    reads = 0
    reset(failing)()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByText('The requests could not be listed.')).toBeVisible()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await expect(await canvas.findByRole('link', { name: 'Wicked' })).toBeVisible()
    await expect(canvas.queryByText('The requests could not be listed.')).toBeNull()
  }}
>
  {@render screen(failing, Surface.PRIVATE)}
</Story>

<Story
  name="Public surface lists only the caller's requests"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(lea)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('button', { name: 'Pending 1' })).toHaveAttribute('aria-pressed', 'true')
    await expect(canvas.getByRole('button', { name: 'All 3' })).toBeVisible()
    await expect(canvas.getByText('Your requests, newest first.')).toBeVisible()

    const list = within(canvas.getByRole('list'))
    await expect(names(list)).toEqual(['Mickey 17'])
    await expect(list.getByText('Requested 2 d ago')).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'All 3' }))
    const all = within(canvas.getByRole('list'))
    await expect(names(all)).toEqual(['Mickey 17', 'The Penguin', 'Silo'])
    // Another requester is never named, and the public surface lists only what is hers.
    await expect(canvas.queryByText(/hugo@example.com|nina@example.com|lea@example.com|owner@github/)).toBeNull()
    await expect(all.getByText('Requested 9 d ago · Approved 8 d ago')).toBeVisible()
    await expect(all.getByText('Requested 4 d ago · Declined 3 d ago')).toBeVisible()

    // Only her pending request offers an action, and it is Withdraw.
    await expect(all.getAllByRole('button').map((button) => button.textContent?.trim())).toEqual(['Withdraw'])
    await expect(rowOf(all, 'Mickey 17').getByRole('button', { name: 'Withdraw' })).toBeVisible()
    await expect(canvas.queryByRole('button', { name: 'Approve' })).toBeNull()
    await expect(canvas.queryByRole('button', { name: 'Decline' })).toBeNull()

    // The navigation shows no count, and the list never asks for everyone's requests.
    await expect(within(canvas.getByRole('complementary')).getByRole('link', { name: 'Requests' })).toBeVisible()
    await expect(lea.listRequests).not.toHaveBeenCalled()
    await expect(lea.getPlacement).not.toHaveBeenCalled()
  }}
>
  {@render screen(lea, Surface.PUBLIC)}
</Story>

<Story
  name="Withdrawing a request"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(withdrawing)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(within(await canvas.findByRole('list')), 'Mickey 17')
    await userEvent.click(row.getByRole('button', { name: 'Withdraw' }))

    await waitFor(() => expect(withdrawing.withdrawRequest).toHaveBeenCalledTimes(1))
    await expect(received(withdrawing.withdrawRequest)).toMatchObject([{ id: 1 }])
    await expect(await canvas.findAllByText('Withdrew your request for Mickey 17.')).not.toHaveLength(0)
    await expect(await canvas.findByRole('heading', { name: 'Nothing to approve' })).toBeVisible()
    await expect(canvas.getByText('Find something in Discover, then request it from its page.')).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'All 2' })).toBeVisible()
  }}
>
  {@render screen(withdrawing, Surface.PUBLIC)}
</Story>

<Story
  name="Public surface without a request"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(nothing)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('button', { name: 'All 0' })).toHaveAttribute('aria-pressed', 'true')
    await expect(canvas.getByRole('heading', { name: 'No requests' })).toBeVisible()
  }}
>
  {@render screen(nothing, Surface.PUBLIC)}
</Story>

<Story
  name="Failed post-withdraw refresh keeps retry visible and locks the stale row"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(failedRefresh)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const button = rowOf(within(await canvas.findByRole('list')), 'Mickey 17').getByRole('button', { name: 'Withdraw' })
    failedRefresh.listMyRequests.mockRejectedValueOnce(new ConnectError('offline', Code.Unavailable))
    await userEvent.click(button)
    await expect(await canvas.findByText('The requests could not be listed.')).toBeVisible()
    await expect(button).toBeDisabled()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await expect(await canvas.findByRole('heading', { name: 'Nothing to approve' })).toBeVisible()
    await expect(failedRefresh.withdrawRequest).toHaveBeenCalledTimes(1)
  }}
>
  {@render screen(failedRefresh, Surface.PUBLIC)}
</Story>

<Story
  name="A stale action stays visible after its row disappears"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(staleAction)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(within(await canvas.findByRole('list')), 'Mickey 17')
    await staleAction.requests.withdrawRequest({ id: 1 })
    staleAction.listMyRequests.mockRejectedValueOnce(new ConnectError('offline', Code.Unavailable))
    const button = row.getByRole('button', { name: 'Withdraw' })
    await userEvent.click(button)
    await expect(await canvas.findByText('The requests could not be listed.')).toBeVisible()
    await expect(button).toBeDisabled()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await expect(await canvas.findByRole('heading', { name: 'Nothing to approve' })).toBeVisible()
    await expect(canvas.getByText('Something went wrong. no such request')).toBeVisible()
  }}
>
  {@render screen(staleAction, Surface.PUBLIC)}
</Story>

<Story
  name="Dismissing a held approval cannot start another request action"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(heldApproval)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const first = rowOf(within(await canvas.findByRole('list')), 'Mickey 17')
    await userEvent.click(first.getByRole('button', { name: 'Approve' }))
    const dialog = await dialogOf(canvas, 'Approve Mickey 17')
    const write = Promise.withResolvers<never>()
    heldApproval.approveRequest.mockImplementationOnce(() => write.promise)
    await userEvent.click(dialog.getByRole('button', { name: 'Approve' }))
    await waitFor(() => expect(heldApproval.approveRequest).toHaveBeenCalledTimes(1))
    try {
      await userEvent.click(dialog.getByRole('button', { name: 'Cancel' }))
      await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
      await expect(rowOf(canvas, 'Wicked').getByRole('button', { name: 'Approve' })).toBeDisabled()
    } finally {
      write.reject(new ConnectError('not pending', Code.FailedPrecondition))
    }
    await expect(await canvas.findByText('Something went wrong. not pending')).toBeVisible()
    const next = rowOf(canvas, 'Wicked').getByRole('button', { name: 'Approve' })
    await waitFor(() => expect(next).toBeEnabled())
    await userEvent.click(next)
    await dialogOf(canvas, 'Approve Wicked')
  }}
>
  {@render screen(heldApproval, Surface.PRIVATE)}
</Story>

<Story
  name="A metadata-less request still identifies its title and approval"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(noMetadata)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('link', { name: 'Movie #696506' })).toHaveAttribute('href', '/movie/696506')
    await userEvent.click(canvas.getByRole('button', { name: 'Approve' }))
    await dialogOf(canvas, 'Approve Movie #696506')
  }}
>
  {@render screen(noMetadata, Surface.PRIVATE)}
</Story>

<Story
  name="Failed placement choices can be reloaded without losing the defaults"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(failedPlacement)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    failedPlacement.listRootFolders.mockRejectedValueOnce(new ConnectError('offline', Code.Unavailable))
    const row = rowOf(within(await canvas.findByRole('list')), 'Mickey 17')
    await userEvent.click(row.getByRole('button', { name: 'Approve' }))
    const dialog = await dialogOf(canvas, 'Approve Mickey 17')
    await expect(await dialog.findByRole('alert')).toHaveTextContent('Something went wrong. offline')
    await userEvent.click(dialog.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(dialog.getByLabelText('Root folder')).toHaveDisplayValue('/mnt/usb/movies'))
    await expect(dialog.getByLabelText('Quality profile')).toHaveDisplayValue('UHD - 2160p')
    await expect(dialog.queryByRole('alert')).toBeNull()
  }}
>
  {@render screen(failedPlacement, Surface.PRIVATE)}
</Story>

<Story
  name="A rejected approval can be retried in its own dialog"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(failedApproval)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(within(await canvas.findByRole('list')), 'Mickey 17')
    await userEvent.click(row.getByRole('button', { name: 'Approve' }))
    const dialog = await dialogOf(canvas, 'Approve Mickey 17')
    failedApproval.approveRequest.mockRejectedValueOnce(new ConnectError('offline', Code.Unavailable))
    const submit = dialog.getByRole('button', { name: 'Approve' })
    await userEvent.click(submit)
    await expect(await dialog.findByRole('alert')).toHaveTextContent('Something went wrong. offline')
    await userEvent.click(submit)
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(canvas.queryByRole('link', { name: 'Mickey 17' })).toBeNull()
  }}
>
  {@render screen(failedApproval, Surface.PRIVATE)}
</Story>
