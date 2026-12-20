<script module lang="ts">
  import { page } from '$app/state'
  import { create } from '@bufbuild/protobuf'
  import { timestampFromDate } from '@bufbuild/protobuf/wkt'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { desktop, phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import { IssueSchema } from '@/gen/armadarr/v1/issues_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { TaskSchema, TaskService, TaskState } from '@/gen/armadarr/v1/tasks_pb'
  import type { Task } from '@/gen/armadarr/v1/tasks_pb'
  import SettingsLayout from '@/routes/settings/+layout.svelte'

  import Tasks from './tasks.svelte'

  const { Story } = defineMeta({ component: Tasks, parameters: { layout: 'padded' }, title: 'Features/Tasks' })

  const second = 1000
  const minute = 60 * second
  const hour = 60 * minute

  const at = (offset: number) => timestampFromDate(new Date(Date.now() + offset))

  interface TaskFields {
    /** How long ago the last run finished, and how long it took. Never ran when unset. */
    last?: { ago: number; took: number }
    failure?: { id: number; params?: Record<string, string>; reason: string }
    name: string
    /** How long until the next run. Unset while pending or running. */
    next?: number
    queued?: boolean
    state?: TaskState
  }

  const taskFixture = ({ failure, last, name, next, queued = false, state = TaskState.IDLE }: TaskFields): Task =>
    create(TaskSchema, {
      failure:
        failure === undefined
          ? undefined
          : create(IssueSchema, { ...failure, firstSeenAt: at(-(last?.ago ?? 0)), scope: 'run', source: name, subject: 'guide' }),
      failures: failure === undefined ? 0 : 1,
      finishedAt: last === undefined ? undefined : at(-last.ago),
      name,
      nextAt: next === undefined ? undefined : at(next),
      queued,
      startedAt: last === undefined ? undefined : at(-last.ago - last.took),
      state,
    })

  const guideError = 'GET https://codeload.github.com/TRaSH-Guides/Guides: 503 Service Unavailable'
  const guideText = `Could not download the TRaSH guide: ${guideError}`
  const guideFailure = {
    id: 7,
    params: { error: guideError },
    reason: 'guide_unavailable',
  }

  /** Jobs in registration order, built when listed so that their times stay relative to the call. */
  const jobs = () => [
    taskFixture({ failure: guideFailure, last: { ago: 3 * minute, took: 4 * second }, name: 'profiles.sync', next: hour }),
    taskFixture({ last: { ago: 3 * hour, took: 4 * minute + 12 * second }, name: 'library.scan', queued: true, state: TaskState.RUNNING }),
    taskFixture({ name: 'library.refresh', state: TaskState.PENDING }),
    taskFixture({ last: { ago: 40 * second, took: 95 * second }, name: 'example.job', next: 90 * minute }),
  ]

  const quietJobs = () => [
    taskFixture({ last: { ago: 20 * hour, took: 2 * minute }, name: 'profiles.sync', next: 4 * hour }),
    taskFixture({ last: { ago: hour, took: 30 * second }, name: 'library.scan', state: TaskState.RUNNING }),
  ]

  /** The generated task service over a router transport. `RunTask` makes the named job wait for the running one. */
  const stubTasks = (initial: () => Task[]) => {
    let stored = initial()

    const listTasks = fn(async () => ({ tasks: stored }))
    const runTask = fn(async ({ name }: { name: string }) => {
      const current = stored.find((task) => task.name === name)
      if (current === undefined) {
        throw new ConnectError('unknown task', Code.NotFound)
      }
      stored = stored.map((task) => (task === current ? create(TaskSchema, { ...task, nextAt: undefined, state: TaskState.PENDING }) : task))
      return {}
    })

    const transport = createRouterTransport(({ service }) => {
      service(TaskService, { listTasks, runTask })
    })

    return {
      client: createClient(TaskService, transport),
      listTasks,
      reset() {
        stored = initial()
        for (const mock of [listTasks, runTask]) {
          mock.mockReset()
        }
      },
      runTask,
      /** What the jobs look like from the next `ListTasks` on. */
      set(next: Task[]) {
        stored = next
      },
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

  const rowOf = (canvas: ReturnType<typeof within>, label: string) => {
    const row = canvas.getByText(label).closest('li')
    if (row === null) {
      throw new Error(`no row for ${label}`)
    }
    return within(row)
  }

  /** Whether each element comes after the one before it in the document. */
  const inOrder = (elements: readonly HTMLElement[]) =>
    elements.every(
      (element, index) => index === 0 || Boolean(elements[index - 1]?.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING)
    )

  const answers: PromiseWithResolvers<{ tasks: Task[] }>[] = []

  const overview = stubTasks(jobs)
  const slow = stubTasks(quietJobs)
  const listing = stubTasks(jobs)
  const running = stubTasks(jobs)
  const runFailing = stubTasks(jobs)
  const refreshing = stubTasks(quietJobs)
  const refreshFailing = stubTasks(quietJobs)
  const broken = stubTasks(jobs)
  const narrow = stubTasks(jobs)
  const screen = stubTasks(jobs)
  const screenNarrow = stubTasks(jobs)

  const area = '/settings/tasks'
  const fullscreen = { layout: 'fullscreen' }
  const atArea = () => {
    page.url = new URL(area, location.origin)
  }
</script>

<Story name="Overview" asChild beforeEach={() => overview.reset()}>
  <Tasks client={overview.client} />
</Story>

<Story
  name="List"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => listing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('region', { name: 'Tasks' })).toBeVisible()
    await canvas.findByText('TRaSH guide sync')
    await expect(canvas.getAllByRole('listitem')).toHaveLength(4)
    await expect(inOrder(['TRaSH guide sync', 'Library scan', 'Metadata refresh', 'example.job'].map((label) => canvas.getByText(label)))).toBe(true)

    const sync = rowOf(canvas, 'TRaSH guide sync')
    await expect(sync.getByText('Failed')).toBeVisible()
    await expect(sync.getByText('3 min ago')).toBeVisible()
    await expect(sync.getByText('4 s')).toBeVisible()
    await expect(sync.getByText('Retry in 1 h')).toBeVisible()
    await expect(sync.getByText(guideText)).toBeVisible()
    await expect(getComputedStyle(sync.getByText(guideText)).color).toBe(tokenColor('--fail', 'color'))
    await expect(sync.getByRole('link', { name: 'Open profiles' })).toHaveAttribute('href', '/settings/profiles')
    await expect(sync.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#7')
    await expect(sync.getByRole('button', { name: 'Run now: TRaSH guide sync' })).toBeEnabled()

    const scan = rowOf(canvas, 'Library scan')
    await expect(scan.getByText('Running · 1 more queued')).toBeVisible()
    await expect(scan.getByText('3 h ago')).toBeVisible()
    await expect(scan.getByText('4 min 12 s')).toBeVisible()
    await expect(scan.getByText('Running now')).toBeVisible()
    await expect(scan.getByRole('button', { name: 'Run now: Library scan' })).toBeDisabled()
    await expect(scan.queryByRole('link')).toBeNull()

    const refresh = rowOf(canvas, 'Metadata refresh')
    await expect(refresh.getByText('Waiting for Library scan')).toBeVisible()
    await expect(refresh.getByText('Never')).toBeVisible()
    await expect(refresh.getByText('After Library scan')).toBeVisible()
    await expect(refresh.getByRole('button', { name: 'Run now: Metadata refresh' })).toBeDisabled()

    const example = rowOf(canvas, 'example.job')
    await expect(example.getByText('Succeeded')).toBeVisible()
    await expect(example.getByText('just now')).toBeVisible()
    await expect(example.getByText('1 min 35 s')).toBeVisible()
    await expect(example.getByText('In 1 h 30 min')).toBeVisible()
    await expect(example.getByRole('button', { name: 'Run now: example.job' })).toBeEnabled()
    await expect(example.queryByRole('link')).toBeNull()
  }}
>
  <Tasks client={listing.client} />
</Story>

<Story
  name="Run now"
  asChild
  tags={['!dev']}
  beforeEach={() => running.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByText('TRaSH guide sync')
    await userEvent.click(canvas.getByRole('button', { name: 'Run now: example.job' }))
    await waitFor(() => expect(running.runTask).toHaveBeenCalledTimes(1))
    await expect(running.runTask.mock.calls[0]?.[0]?.name).toBe('example.job')
    const example = rowOf(canvas, 'example.job')
    await waitFor(() => expect(example.getByText('Waiting for Library scan')).toBeVisible())
    await expect(example.getByRole('button', { name: 'Run now: example.job' })).toBeDisabled()
    await expect(canvas.getByRole('button', { name: 'Run now: TRaSH guide sync' })).toBeEnabled()
  }}
>
  <Tasks client={running.client} />
</Story>

<Story
  name="Run now failing"
  asChild
  tags={['!dev']}
  beforeEach={() => runFailing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    runFailing.runTask.mockImplementationOnce(() => {
      throw new ConnectError('task manager stopped', Code.Unavailable)
    })
    await canvas.findByText('TRaSH guide sync')
    const sync = rowOf(canvas, 'TRaSH guide sync')
    await userEvent.click(sync.getByRole('button', { name: 'Run now: TRaSH guide sync' }))
    const alert = await sync.findByRole('alert')
    await expect(alert).toHaveTextContent('task manager stopped')
    await expect(alert).not.toHaveTextContent('unavailable')
    await expect(sync.getByRole('button', { name: 'Run now: TRaSH guide sync' })).toBeEnabled()
    await expect(sync.getByText('Failed')).toBeVisible()
  }}
>
  <Tasks client={runFailing.client} />
</Story>

<Story
  name="Refreshing every 5 seconds"
  asChild
  tags={['!dev']}
  beforeEach={() => refreshing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const scan = await waitFor(() => {
      const row = rowOf(canvas, 'Library scan')
      expect(row.getByText('Running')).toBeVisible()
      return row
    })
    await expect(refreshing.listTasks).toHaveBeenCalledTimes(1)
    refreshing.set([
      taskFixture({ last: { ago: 20 * hour, took: 2 * minute }, name: 'profiles.sync', next: 4 * hour }),
      taskFixture({ last: { ago: second, took: 30 * second }, name: 'library.scan', next: 12 * hour }),
    ])
    await waitFor(() => expect(scan.getByText('Succeeded')).toBeVisible(), { timeout: 8000 })
    await expect(refreshing.listTasks).toHaveBeenCalledTimes(2)
    await expect(scan.getByText('In 12 h')).toBeVisible()
  }}
>
  <Tasks client={refreshing.client} />
</Story>

<Story
  name="Server slower than the refresh"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    slow.reset()
    answers.length = 0
    // Every read waits for the story to answer it.
    slow.listTasks.mockImplementation(() => {
      const answer = Promise.withResolvers<{ tasks: Task[] }>()
      answers.push(answer)
      return answer.promise
    })
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    // Past the refresh interval, with the first read still waiting.
    await new Promise<void>((resolve) => setTimeout(resolve, 5500))
    await expect(canvas.queryByRole('listitem')).toBeNull()
    await expect(canvas.getByRole('region', { name: 'Tasks' }).querySelector('[aria-busy="true"]')).not.toBeNull()
    answers[0]?.resolve({ tasks: quietJobs() })
    await expect(await canvas.findByText('Library scan')).toBeVisible()
    await expect(canvas.queryByRole('region', { name: 'Tasks' })?.querySelector('[aria-busy="true"]')).toBeNull()
  }}
>
  <Tasks client={slow.client} />
</Story>

<Story
  name="Refresh failing"
  asChild
  tags={['!dev']}
  beforeEach={() => refreshFailing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByText('Library scan')
    refreshFailing.listTasks.mockImplementationOnce(() => {
      throw new ConnectError('database down', Code.Unavailable)
    })
    await expect(await canvas.findByText('Something went wrong. database down', {}, { timeout: 8000 })).toBeVisible()
    // The list stays as it was last read.
    await expect(canvas.getByText('Library scan')).toBeVisible()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(canvas.queryByText('Something went wrong. database down')).toBeNull())
  }}
>
  <Tasks client={refreshFailing.client} />
</Story>

<Story
  name="Listing failing"
  asChild
  tags={['!dev']}
  beforeEach={() => broken.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    broken.listTasks.mockImplementationOnce(() => {
      throw new ConnectError('database down', Code.Unavailable)
    })
    await expect(await canvas.findByText('Something went wrong. database down')).toBeVisible()
    await expect(canvas.queryByRole('listitem')).toBeNull()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await expect(await canvas.findByText('TRaSH guide sync')).toBeVisible()
    await expect(canvas.queryByText('Something went wrong. database down')).toBeNull()
  }}
>
  <Tasks client={broken.client} />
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
    await canvas.findByText('TRaSH guide sync')
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)
    const sync = rowOf(canvas, 'TRaSH guide sync')
    const run = sync.getByRole('button', { name: 'Run now: TRaSH guide sync' }).getBoundingClientRect()
    await expect(run.right).toBeLessThanOrEqual(window.innerWidth)
    const times = sync.getByText('Last run').getBoundingClientRect()
    await expect(times.top).toBeGreaterThan(sync.getByText('TRaSH guide sync').getBoundingClientRect().bottom)
  }}
>
  <Tasks client={narrow.client} />
</Story>

<Story
  name="Screen on desktop"
  asChild
  tags={['!dev']}
  globals={desktop}
  parameters={fullscreen}
  beforeEach={() => {
    screen.reset()
    atArea()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const sidebar = within(await canvas.findByRole('complementary'))
    await expect(sidebar.getByRole('link', { name: 'Settings' })).toHaveAttribute('aria-current', 'page')
    await expect(sidebar.getByRole('link', { name: 'Issues' })).toHaveAttribute('href', '/issues')
    await expect(sidebar.getByRole('link', { name: 'Issues' })).not.toHaveAttribute('aria-current')

    const menu = within(canvas.getByRole('navigation', { name: 'Settings' }))
    await expect(menu.getAllByRole('link').map((link) => link.textContent?.trim())).toEqual([
      'Download clients',
      'Indexers',
      'Profiles',
      'Library',
      'Subtitles',
      'Plex',
      'Tasks',
      'Users',
    ])
    await expect(menu.getByRole('link', { name: 'Tasks' })).toHaveAttribute('aria-current', 'page')
    await expect(menu.getByRole('link', { name: 'Tasks' })).toHaveAttribute('href', area)
    await expect(menu.getByRole('link', { name: 'Download clients' })).not.toHaveAttribute('aria-current')
    await expect(menu.getByRole('link', { name: 'Plex' })).toHaveAttribute('href', '/settings/plex')
    await expect(await canvas.findByRole('region', { name: 'Tasks' })).toBeVisible()
    await canvas.findByText('TRaSH guide sync')
  }}
>
  <AppShell currentPath={area} surface={Surface.PRIVATE}>
    <SettingsLayout><Tasks client={screen.client} /></SettingsLayout>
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
    const tabBar = within(await canvas.findByRole('navigation', { name: 'Main' }))
    await expect(tabBar.getByRole('button', { name: 'More' })).toHaveAttribute('aria-current', 'page')
    await canvas.findByText('TRaSH guide sync')
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)
  }}
>
  <AppShell currentPath={area} surface={Surface.PRIVATE}>
    <SettingsLayout><Tasks client={screenNarrow.client} /></SettingsLayout>
  </AppShell>
</Story>
