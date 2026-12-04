<script module lang="ts">
  import { page } from '$app/state'
  import { create } from '@bufbuild/protobuf'
  import { timestampFromDate } from '@bufbuild/protobuf/wkt'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { desktop, phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import { IssueSchema, IssueService } from '@/gen/armadarr/v1/issues_pb'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'

  import IssueDisplay from './issue-display.svelte'
  import Issues from './issues.svelte'

  const { Story } = defineMeta({ component: Issues, parameters: { layout: 'padded' }, title: 'Features/Issues' })

  const minutesAgo = (minutes: number) => timestampFromDate(new Date(Date.now() - minutes * 60_000))

  interface IssueFields {
    dismissed?: boolean
    id: number
    message: string
    minutes: number
    reason?: string
    scope?: string
    source: string
    subject: string
  }

  const issueFixture = ({ dismissed = false, id, message, minutes, reason = 'unexpected_error', scope = 'run', source, subject }: IssueFields) =>
    create(IssueSchema, {
      dismissedAt: dismissed ? minutesAgo(1) : undefined,
      firstSeenAt: minutesAgo(minutes),
      id,
      message,
      reason,
      scope,
      source,
      subject,
    })

  const unreachable = issueFixture({
    id: 1,
    message: 'Seedbox is unreachable: dial tcp 10.0.0.12:8080: connection refused',
    minutes: 12,
    reason: 'client_unreachable',
    scope: '7',
    source: 'downloads.poller',
    subject: '7',
  })
  const guide = issueFixture({
    id: 2,
    message: 'GET https://codeload.github.com/TRaSH-Guides/Guides/tar.gz/refs/heads/master: 503 Service Unavailable',
    minutes: 3 * 60,
    reason: 'guide_unavailable',
    source: 'profiles.sync',
    subject: 'guide',
  })
  const scanFailure = issueFixture({
    id: 3,
    message: 'root folder /mnt/media is not mounted',
    minutes: 2 * 24 * 60,
    reason: 'root_unavailable',
    source: 'library.scan',
    subject: '/mnt/media',
  })
  const unlabeled = issueFixture({
    id: 4,
    message: 'something odd',
    minutes: 5 * 24 * 60,
    source: 'example.source',
    subject: 'odd',
  })
  const dismissed = issueFixture({
    dismissed: true,
    id: 7,
    message: 'No {tmdb-N} token in Notes',
    minutes: 60,
    reason: 'missing_token',
    scope: 'root-1',
    source: 'library.scan',
    subject: '/mnt/media/Notes',
  })

  interface Seed {
    issues: readonly Issue[]
  }

  /**
   * The generated issue service over a router transport, with an issue store that lists newest first and
   * hides dismissed issues unless asked, as the server does.
   */
  const stubIssues = ({ issues }: Seed) => {
    let stored = [...issues]

    const listIssues = fn(async ({ includeDismissed }: { includeDismissed: boolean }) => ({
      issues: stored
        .filter((issue) => includeDismissed || issue.dismissedAt === undefined)
        .toSorted((first, second) => Number(second.firstSeenAt?.seconds ?? 0n) - Number(first.firstSeenAt?.seconds ?? 0n)),
    }))
    const setDismissed = (id: number, on: boolean) => {
      const current = stored.find((issue) => issue.id === id)
      if (current === undefined) {
        throw new ConnectError('issue not found', Code.NotFound)
      }
      stored = stored.map((issue) => (issue === current ? create(IssueSchema, { ...issue, dismissedAt: on ? minutesAgo(0) : undefined }) : issue))
    }
    const dismissIssue = fn(async ({ id }: { id: number }) => {
      setDismissed(id, true)
      return {}
    })
    const restoreIssue = fn(async ({ id }: { id: number }) => {
      setDismissed(id, false)
      return {}
    })

    const transport = createRouterTransport(({ service }) => {
      service(IssueService, { dismissIssue, listIssues, restoreIssue })
    })

    return {
      client: createClient(IssueService, transport),
      dismissIssue,
      listIssues,
      /** The source reconciles its scope empty: the issue is gone. */
      remove(id: number) {
        stored = stored.filter((issue) => issue.id !== id)
      },
      reset() {
        stored = [...issues]
        for (const mock of [listIssues, dismissIssue, restoreIssue]) {
          mock.mockReset()
        }
      },
      restoreIssue,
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

  const rowOf = (canvas: ReturnType<typeof within>, text: string | RegExp) => {
    const row = canvas.getByText(text).closest('li')
    if (row === null) {
      throw new Error(`no row for ${String(text)}`)
    }
    return within(row)
  }

  /** Whether each element comes after the one before it in the document. */
  const inOrder = (elements: readonly HTMLElement[]) =>
    elements.every(
      (element, index) => index === 0 || Boolean(elements[index - 1]?.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING)
    )

  const settle = () => new Promise<void>((resolve) => setTimeout(resolve, 100))

  const base = [unreachable, guide, scanFailure, unlabeled, dismissed]
  const overview = stubIssues({ issues: base })
  const listing = stubIssues({ issues: base })
  const dismissal = stubIssues({ issues: base })
  const vanished = stubIssues({ issues: base })
  const failing = stubIssues({ issues: base })
  const targeted = stubIssues({ issues: base })
  const unlisted = stubIssues({ issues: base })
  const targetedActive = stubIssues({ issues: base })
  const slowRetry = stubIssues({ issues: base })
  const staleRead = Promise.withResolvers<{ issues: Issue[] }>()
  const empty = stubIssues({ issues: [] })
  const onlyDismissed = stubIssues({ issues: [dismissed] })
  const broken = stubIssues({ issues: base })
  const narrow = stubIssues({ issues: base })

  const filler = Array.from({ length: 14 }, (_unused, index) =>
    issueFixture({
      id: 100 + index,
      message: `Filler problem ${index}`,
      minutes: 1000 + index,
      source: 'library.scan',
      subject: `/filler/${index}`,
    })
  )
  const lastOfMany = issueFixture({
    dismissed: true,
    id: 8,
    message: 'The oldest dismissed problem',
    minutes: 100_000,
    source: 'library.scan',
    subject: '/far',
  })
  const long = stubIssues({ issues: [...filler, lastOfMany] })

  const noteIssue = issueFixture({
    id: 9,
    message: 'Seedbox is unreachable: connection refused',
    minutes: 2,
    reason: 'client_unreachable',
    scope: '7',
    source: 'downloads.poller',
    subject: '7',
  })
  const dismissedNote = issueFixture({ dismissed: true, id: 10, message: 'A dismissed problem', minutes: 2, source: 'library.scan', subject: 's' })
</script>

<Story name="Overview" asChild beforeEach={() => overview.reset()}>
  <Issues client={overview.client} />
</Story>

<Story
  name="List"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => listing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Issues' })).toBeVisible()
    await canvas.findByText(unreachable.message)
    // Newest first, and the dismissed one is not listed.
    await expect(canvas.getAllByRole('listitem')).toHaveLength(4)
    await expect(inOrder([unreachable, guide, scanFailure, unlabeled].map((issue) => canvas.getByText(issue.message)))).toBe(true)
    await expect(canvas.queryByText(dismissed.message)).toBeNull()
    await expect(canvas.getByRole('checkbox', { name: 'Show dismissed' })).not.toBeChecked()

    const client = rowOf(canvas, unreachable.message)
    await expect(client.getByText('7')).toBeVisible()
    await expect(client.getByText('Download clients · 12 min ago')).toBeVisible()
    await expect(client.getByRole('link', { name: 'Edit client' })).toHaveAttribute('href', '/settings/download-clients?edit=7')
    await expect(client.getByRole('button', { name: 'Dismiss' })).toBeVisible()

    const sync = rowOf(canvas, guide.message)
    await expect(sync.getByText('TRaSH guide sync · 3 h ago')).toBeVisible()
    await expect(sync.getByRole('link', { name: 'Open profiles' })).toHaveAttribute('href', '/settings/profiles')

    const scan = rowOf(canvas, scanFailure.message)
    await expect(scan.getByText('Library scan · 2 d ago')).toBeVisible()
    await expect(scan.queryByRole('link')).toBeNull()
    const other = rowOf(canvas, unlabeled.message)
    await expect(other.getByText('example.source · 5 d ago')).toBeVisible()
    await expect(other.queryByRole('link')).toBeNull()

    // The screen shows every issue, so none of them links to itself.
    await expect(canvas.queryByRole('link', { name: 'View issue' })).toBeNull()
    await expect(listing.listIssues).toHaveBeenCalledTimes(1)
    const failureMark = client.getByText(unreachable.message)
    await expect(failureMark).toBeVisible()
  }}
>
  <Issues client={listing.client} />
</Story>

<Story
  name="Opening a dismissed issue"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => targeted.reset()}
  parameters={{ sveltekit_experimental: { state: { page: { url: new URL('/issues#7', location.origin) } } } }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = await waitFor(() => rowOf(canvas, dismissed.message))
    await expect(canvas.getByRole('checkbox', { name: 'Show dismissed' })).toBeChecked()
    const item = canvas.getByText(dismissed.message).closest('li')
    await expect(item).toHaveAttribute('aria-current', 'location')
    await expect(getComputedStyle(item as HTMLElement).backgroundColor).toBe(tokenColor('--accent-soft', 'background-color'))
    await expect(row.getByText('Dismissed')).toBeVisible()
    await expect(row.getByRole('button', { name: 'Restore' })).toBeVisible()
    const marked = canvas.getAllByRole('listitem').filter((li) => li.hasAttribute('aria-current'))
    await expect(marked).toHaveLength(1)
  }}
>
  <Issues client={targeted.client} target={page.url.hash.slice(1)} />
</Story>

<Story
  name="Dismissing the issue that was opened"
  asChild
  tags={['!dev']}
  beforeEach={() => targetedActive.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(canvas, await canvas.findByText(guide.message).then(() => guide.message))
    await expect(canvas.getByText(guide.message).closest('li')).toHaveAttribute('aria-current', 'location')
    await userEvent.click(row.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(canvas.queryByText(guide.message)).toBeNull())
    await expect(targetedActive.listIssues).toHaveBeenCalledTimes(2)
    await expect(canvas.getByRole('checkbox', { name: 'Show dismissed' })).not.toBeChecked()
    await expect(canvas.getByText(unreachable.message)).toBeVisible()
  }}
>
  <Issues client={targetedActive.client} target={String(guide.id)} />
</Story>

<Story
  name="Opening an issue that is not listed"
  asChild
  tags={['!dev']}
  beforeEach={() => unlisted.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByText(unreachable.message)
    await expect(canvas.getByRole('checkbox', { name: 'Show dismissed' })).not.toBeChecked()
    await expect(canvas.getAllByRole('listitem').some((li) => li.hasAttribute('aria-current'))).toBe(false)
  }}
>
  <Issues client={unlisted.client} target="not-an-id" />
</Story>

<Story
  name="Opening an issue far down the list"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => long.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const item = (await waitFor(() => canvas.getByText(lastOfMany.message))).closest('li') as HTMLElement
    await expect(item).toHaveAttribute('aria-current', 'location')
    await waitFor(() => {
      const box = item.getBoundingClientRect()
      expect(box.top).toBeGreaterThanOrEqual(0)
      expect(box.bottom).toBeLessThanOrEqual(window.innerHeight)
    })
  }}
>
  <Issues client={long.client} target={String(lastOfMany.id)} />
</Story>

<Story
  name="Dismissing and restoring"
  asChild
  tags={['!dev']}
  beforeEach={() => dismissal.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(canvas, await canvas.findByText(guide.message).then(() => guide.message))
    await userEvent.click(row.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(canvas.queryByText(guide.message)).toBeNull())
    await expect(dismissal.dismissIssue).toHaveBeenCalledTimes(1)
    await expect(dismissal.dismissIssue.mock.calls[0]?.[0]?.id).toBe(guide.id)
    await expect(dismissal.restoreIssue).not.toHaveBeenCalled()
    await expect(canvas.getByText(unreachable.message)).toBeVisible()

    await userEvent.click(canvas.getByRole('checkbox', { name: 'Show dismissed' }))
    const dismissedRow = rowOf(canvas, guide.message)
    await expect(dismissedRow.getByText('Dismissed')).toBeVisible()
    await expect(dismissedRow.queryByRole('button', { name: 'Dismiss' })).toBeNull()
    await userEvent.click(dismissedRow.getByRole('button', { name: 'Restore' }))
    await waitFor(() => expect(rowOf(canvas, guide.message).queryByText('Dismissed')).toBeNull())
    await expect(dismissal.restoreIssue).toHaveBeenCalledTimes(1)
    await expect(dismissal.restoreIssue.mock.calls[0]?.[0]?.id).toBe(guide.id)
    await expect(rowOf(canvas, guide.message).getByRole('button', { name: 'Dismiss' })).toBeVisible()
  }}
>
  <Issues client={dismissal.client} />
</Story>

<Story
  name="Dismissing an issue the source already cleared"
  asChild
  tags={['!dev']}
  beforeEach={() => vanished.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(canvas, await canvas.findByText(guide.message).then(() => guide.message))
    vanished.remove(guide.id)
    await userEvent.click(row.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(canvas.queryByText(guide.message)).toBeNull())
    await expect(vanished.listIssues).toHaveBeenCalledTimes(2)
    await expect(canvas.queryByRole('alert')).toBeNull()
    await expect(canvas.getByText(unreachable.message)).toBeVisible()
  }}
>
  <Issues client={vanished.client} />
</Story>

<Story
  name="Dismiss failing"
  asChild
  tags={['!dev']}
  beforeEach={() => failing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    failing.dismissIssue.mockImplementationOnce(() => {
      throw new ConnectError('database busy', Code.Unavailable)
    })
    const row = rowOf(canvas, await canvas.findByText(guide.message).then(() => guide.message))
    await userEvent.click(row.getByRole('button', { name: 'Dismiss' }))
    const alert = await row.findByRole('alert')
    await expect(alert).toHaveTextContent('database busy')
    await expect(alert).not.toHaveTextContent('unavailable')
    await expect(getComputedStyle(alert).color).toBe(tokenColor('--fail', 'color'))
    await expect(canvas.getByText(guide.message)).toBeVisible()
    await expect(row.getByRole('button', { name: 'Dismiss' })).toBeEnabled()
    await expect(failing.listIssues).toHaveBeenCalledTimes(1)
  }}
>
  <Issues client={failing.client} />
</Story>

<Story
  name="Nothing needs attention"
  asChild
  tags={['!dev']}
  beforeEach={() => empty.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Nothing needs attention' })).toBeVisible()
    await expect(canvas.queryByRole('listitem')).toBeNull()
  }}
>
  <Issues client={empty.client} />
</Story>

<Story
  name="Only dismissed issues"
  asChild
  tags={['!dev']}
  beforeEach={() => onlyDismissed.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Nothing needs attention' })).toBeVisible()
    await userEvent.click(canvas.getByRole('checkbox', { name: 'Show dismissed' }))
    await expect(canvas.getByText(dismissed.message)).toBeVisible()
    await expect(canvas.queryByRole('heading', { name: 'Nothing needs attention' })).toBeNull()
  }}
>
  <Issues client={onlyDismissed.client} />
</Story>

<Story
  name="Slow retry after a dismissal"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    slowRetry.reset()
    // The first read fails, the second hangs and the rest answer at once.
    slowRetry.listIssues
      .mockImplementationOnce(() => {
        throw new ConnectError('database down', Code.Unavailable)
      })
      .mockImplementationOnce(() => staleRead.promise)
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Try again' }))
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    const row = rowOf(canvas, await canvas.findByText(guide.message).then(() => guide.message))
    await userEvent.click(row.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(canvas.queryByText(guide.message)).toBeNull())

    // The hanging read answers last, with the list as it was before the dismissal.
    staleRead.resolve({ issues: [unreachable, guide] })
    await settle()
    await expect(canvas.queryByText(guide.message)).toBeNull()
    await expect(canvas.getByText(unreachable.message)).toBeVisible()
  }}
>
  <Issues client={slowRetry.client} />
</Story>

<Story
  name="Listing failing"
  asChild
  tags={['!dev']}
  beforeEach={() => broken.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    broken.listIssues.mockImplementationOnce(() => {
      throw new ConnectError('database down', Code.Unavailable)
    })
    await expect(await canvas.findByText('database down')).toBeVisible()
    await expect(canvas.queryByRole('listitem')).toBeNull()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await expect(await canvas.findByText(unreachable.message)).toBeVisible()
    await expect(canvas.queryByText('database down')).toBeNull()
  }}
>
  <Issues client={broken.client} />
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
    await canvas.findByText(guide.message)
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)
    const row = rowOf(canvas, guide.message)
    const button = row.getByRole('button', { name: 'Dismiss' }).getBoundingClientRect()
    await expect(button.right).toBeLessThanOrEqual(window.innerWidth)
  }}
>
  <Issues client={narrow.client} />
</Story>

<Story
  name="Note"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const note = within(canvas.getByText('Seedbox is unreachable: connection refused').closest('div') as HTMLElement)
    await expect(note.getByText('Its last known downloads stay dimmed.')).toBeVisible()
    await expect(note.getByRole('link', { name: 'Edit client' })).toHaveAttribute('href', '/settings/download-clients?edit=7')
    await expect(note.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#11')
  }}
>
  <IssueDisplay detail="Its last known downloads stay dimmed." issue={create(IssueSchema, { ...noteIssue, id: 11 })} />
</Story>

<Story
  name="Note on the screen of its fix"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByText('Seedbox is unreachable: connection refused')).toBeVisible()
    await expect(canvas.queryByRole('link', { name: 'Edit client' })).toBeNull()
    await expect(canvas.getByRole('link', { name: 'View issue' })).toBeVisible()
  }}
>
  <IssueDisplay here="/settings/download-clients" issue={noteIssue} />
</Story>

<Story
  name="Note of a dismissed issue"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByText(dismissedNote.message)).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#10')
    await expect(canvas.queryByText('Dismissed')).toBeNull()
  }}
>
  <IssueDisplay issue={dismissedNote} />
</Story>
