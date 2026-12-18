<script module lang="ts">
  import { timestampNow } from '@bufbuild/protobuf/wkt'
  import { createClient, createRouterTransport } from '@connectrpc/connect'
  import { homeStub, recoveringSystem, unreadable } from '@storybook-helpers/home-stub'
  import { phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, within } from 'storybook/test'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import { ConnectionStatus, DownloadStatus } from '@/gen/armadarr/v1/download_clients_pb'
  import { IssueService } from '@/gen/armadarr/v1/issues_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'

  import Home from './home.svelte'

  const { Story } = defineMeta({ parameters: { layout: 'fullscreen' }, title: 'Features/Home' })

  const populated = homeStub()
  const recentStart = homeStub({ history: [1_000_000n, 4_000_000n, 2_000_000n] })
  const paired = homeStub({ secondClient: true })
  const empty = homeStub({ empty: true })
  const recovering = recoveringSystem()
  const waiting = homeStub({ holdStatus: true })
  const subtitleIssues = createClient(
    IssueService,
    createRouterTransport(({ service }) => {
      service(IssueService, {
        listIssues: () => ({
          issues: [81, 82, 83, 84].map((id) => ({
            id,
            params: { language: id === 84 ? 'fr' : 'en', media_file_id: String(id === 84 ? 81 : id), tmdb_id: '600' },
            reason: id === 83 ? 'unverified_subtitle' : 'missing_subtitle',
            scope: 'series/7',
            source: id === 83 ? 'subtitles.check' : 'subtitles.search',
            subject: `/series/${id}`,
          })),
        }),
      })
    })
  )

  const tokenColor = (token: string) => {
    const probe = document.createElement('span')
    probe.style.color = `var(--${token})`
    document.body.append(probe)
    const { color } = getComputedStyle(probe)
    probe.remove()
    return color
  }

  const checkLayout = async (canvasElement: HTMLElement, width: number) => {
    const canvas = within(canvasElement)
    await expect(window.innerWidth).toBe(width)
    await expect(canvas.getByRole('heading', { level: 1, name: 'Home' })).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Home' })).toHaveAttribute('aria-current', 'page')
    await canvas.findByRole('link', { name: /Past Lives/ })
    await Promise.all(
      ['Needs you', 'Downloads', 'Server', 'Library', 'Recently added'].map((name) => expect(canvas.getByRole('region', { name })).toBeVisible())
    )
    const attention = canvas.getByRole('region', { name: 'Needs you' }).getBoundingClientRect()
    const downloads = canvas.getByRole('region', { name: 'Downloads' }).getBoundingClientRect()
    const panelGap = width === 390 ? downloads.top - attention.bottom : downloads.left - attention.right
    await expect(panelGap).toBeGreaterThan(0)
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(width)
  }
</script>

{#snippet home(clients = populated)}
  <AppShell currentPath="/" surface={Surface.PRIVATE}><Home {...clients} /></AppShell>
{/snippet}

<Story name="Overview" asChild globals={{ viewport: { value: 'wide' } }}>
  {@render home()}
</Story>

<Story name="Overview on a phone" asChild globals={phone}>
  {@render home()}
</Story>

<Story name="All clear" asChild>
  {@render home(empty)}
</Story>

<Story name="Partial outage" asChild>
  {@render home({ ...populated, issues: unreadable.issues, library: unreadable.library })}
</Story>

<Story
  name="Desktop"
  tags={['!dev']}
  asChild
  globals={{ viewport: { value: 'wide' } }}
  play={async ({ canvasElement }) => checkLayout(canvasElement, 1440)}
>
  {@render home()}
</Story>

<Story
  name="Needs attention"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const needs = within(canvas.getByRole('region', { name: 'Needs you' }))
    const date = new Intl.DateTimeFormat('en', { weekday: 'long', month: 'long', day: 'numeric' }).format(new Date())
    await expect(await canvas.findByText(`${date} · 8 things to look at`)).toBeVisible()
    const rows = needs.getAllByRole('listitem')
    await expect(rows.map((row) => within(row).getAllByRole('link').at(-1)?.getAttribute('href'))).toEqual([
      '/issues#5',
      '/issues#4',
      '/issues#3',
      '/issues',
      '/downloads',
      '/downloads',
      '/requests',
    ])
    await expect(rows[3]).toHaveTextContent('2 more issues')
    await expect(within(rows[3]).getByRole('link', { name: 'View all' })).toBeVisible()
    await expect(rows[4]).toHaveTextContent('Holdovers failed')
    await expect(rows[5]).toHaveTextContent('Shogun is stalled')
    await expect(rows[6]).toHaveTextContent('4 requests to approve')
    await expect(rows[6]).toHaveTextContent('First, Second, Third, and more. The oldest is 2 d old.')
    await expect(needs.queryByText('Folder 6')).toBeNull()
  }}
>
  {@render home()}
</Story>

<Story
  name="Missing subtitles count as one item, reviews stay separate"
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const needs = within(canvas.getByRole('region', { name: 'Needs you' }))
    await expect(await needs.findByText('Missing subtitles')).toBeVisible()
    await expect(needs.getByText('2 videos with missing subtitle files or tracks.')).toBeVisible()
    await expect(needs.getByRole('link', { name: 'Review' })).toHaveAttribute('href', '/subtitles')
    await expect(needs.getAllByRole('listitem')).toHaveLength(2)
    await expect(needs.getByText(/subtitle could not be verified and needs review/)).toBeVisible()
    await expect(needs.getByText('Subtitle checks')).toBeVisible()
    await expect(needs.getByRole('link', { name: 'Open file' })).toHaveAttribute('href', '/tv/600?media=83')
    await expect(await canvas.findByText(/ · 2 things to look at$/)).toBeVisible()
  }}
>
  {@render home({ ...empty, issues: subtitleIssues })}
</Story>

<Story
  name="Live downloads"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const downloads = within(canvas.getByRole('region', { name: 'Downloads' }))
    await expect(await downloads.findByText('2.0 MB/s')).toBeVisible()
    const list = downloads.getAllByRole('listitem')
    await expect(list.map((row) => [within(row).getByRole('link').getAttribute('href'), row.querySelector('b')?.textContent])).toEqual([
      ['/downloads', 'Torrent 5'],
      ['/downloads', 'Torrent 4'],
      ['/downloads', 'Torrent 3'],
      ['/downloads', 'Torrent 2'],
    ])
    const chart = downloads.getByRole('img', { name: 'Total download speed over the last 2 minutes' })
    const trace = chart.querySelector<SVGPathElement>('path.line')
    if (!trace) throw new Error('No download speed trace')
    const initial = trace.getBBox()
    await expect(initial.width).toBeGreaterThan(0)
    await expect(initial.width).toBeLessThan(20)
    recentStart.publish({ case: 'speedSampled', value: { bytesPerSecond: 8_000_000n } })
    recentStart.publish({ case: 'itemsChanged', value: { clientId: 1, removed: ['shogun'] } })
    await expect(await downloads.findByText('8.0 MB/s')).toBeVisible()
    await expect(trace.getBBox().width).toBeGreaterThan(initial.width)
    await expect(await canvas.findByText(/ · 7 things to look at$/)).toBeVisible()
    await expect(canvas.queryByText('Shogun is stalled')).toBeNull()
  }}
>
  {@render home(recentStart)}
</Story>

<Story
  name="A client goes offline"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const downloads = within(canvas.getByRole('region', { name: 'Downloads' }))
    await expect(await downloads.findByText(/4 downloading/)).toBeVisible()
    paired.publish({ case: 'clientStateChanged', value: { clientId: 1, state: { status: ConnectionStatus.UNREACHABLE } } })
    await expect(await downloads.findByText(/1 downloading/)).toBeVisible()
    await expect(downloads.getAllByRole('listitem')).toHaveLength(1)
    await expect(downloads.getByRole('link', { name: /Remote torrent/ })).toBeVisible()
    const needs = within(canvas.getByRole('region', { name: 'Needs you' }))
    await expect(needs.getByText('Holdovers failed')).toBeVisible()
    await expect(needs.getByText('Shogun is stalled')).toBeVisible()
    await expect(canvas.getByText(/ · 9 things to look at$/)).toBeVisible()
  }}
>
  {@render home(paired)}
</Story>

<Story
  name="Updating a focused torrent"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const downloads = within(canvas.getByRole('region', { name: 'Downloads' }))
    const needs = within(canvas.getByRole('region', { name: 'Needs you' }))
    const active = await downloads.findByRole('link', { name: /Remote torrent/ })
    active.focus()
    paired.publish({
      case: 'itemsChanged',
      value: {
        clientId: 2,
        upserted: [{ id: '5', name: 'Remote torrent updated', addedAt: timestampNow(), progress: 0.75, status: DownloadStatus.DOWNLOADING }],
      },
    })
    const updated = await downloads.findByRole('link', { name: /Remote torrent updated/ })
    const activeFocused = document.activeElement === updated
    await expect(downloads.getByRole('link', { name: /Torrent 5/ })).toBeVisible()
    const issueLink = (title: string) => {
      const row = needs.getByText(title).closest('li')
      if (!row) throw new Error(`Missing torrent row: ${title}`)
      return within(row).getByRole('link')
    }
    issueLink('Remote Holdovers failed').focus()
    paired.publish({
      case: 'itemsChanged',
      value: { clientId: 2, upserted: [{ id: 'holdovers', name: 'Updated Holdovers', status: DownloadStatus.STALLED }] },
    })
    await needs.findByText('Updated Holdovers is stalled')
    await expect(needs.getByText('Holdovers failed')).toBeVisible()
    await expect([activeFocused, document.activeElement === issueLink('Updated Holdovers is stalled')]).toEqual([true, true])
  }}
>
  {@render home(paired)}
</Story>

<Story
  name="Live server"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const region = canvas.getByRole('region', { name: 'Server' })
    const server = within(region)
    await canvas.findByText(/ · 8 things to look at$/)
    await expect(region.querySelector('[aria-busy="true"]')).toBeVisible()
    waiting.advance()
    await expect(await server.findByText('/offline')).toBeVisible()
    await expect(server.getByText('Unavailable')).toBeVisible()
    await expect(server.getAllByText('—')).toHaveLength(2)
    const checkBar = async (name: string, value: number, tone: string) => {
      const bar = server.getByRole('progressbar', { name })
      await expect(bar).toHaveAttribute('aria-valuenow', String(value))
      const fill = bar.firstElementChild
      if (!fill) throw new Error(`No fill for ${name}`)
      await expect(getComputedStyle(fill).backgroundColor).toBe(tokenColor(tone))
    }
    await checkBar('/disk-50', 50, 'ok')
    await checkBar('/disk-92', 92, 'wait')
    await checkBar('/disk-96', 96, 'fail')
    await expect(getComputedStyle(server.getByText('8 B free of 120 B')).color).toBe(tokenColor('wait'))
    await expect(getComputedStyle(server.getByText('4 B free of 120 B')).color).toBe(tokenColor('fail'))
    waiting.advance()
    await server.findByText('4 cores')
    await checkBar('CPU', 85, 'wait')
    await checkBar('Memory', 95, 'fail')
    await checkBar('/offline', 60, 'ok')
    await expect(server.queryByText('Unavailable')).toBeNull()
  }}
>
  {@render home(waiting)}
</Story>

<Story
  name="Server reconnects"
  tags={['!dev']}
  asChild
  beforeEach={() => recovering.reset()}
  play={async ({ canvasElement }) => {
    const server = within(within(canvasElement).getByRole('region', { name: 'Server' }))
    await expect(await server.findByText(/monitor offline/)).toBeVisible()
    await expect(await server.findByText(/Server status is no longer updating/, {}, { timeout: 3000 })).toBeVisible()
    await expect(await server.findByRole('progressbar', { name: 'CPU' }, { timeout: 4000 })).toHaveAttribute('aria-valuenow', '32')
    await expect(server.queryByRole('status')).toBeNull()
  }}
>
  {@render home({ ...populated, system: recovering.client })}
</Story>

<Story
  name="Library and new titles"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const library = within(canvas.getByRole('region', { name: 'Library' }))
    await expect(await library.findByText('2')).toBeVisible()
    await expect(library.getAllByRole('definition').map((el) => el.textContent)).toEqual(['2', '1', '3'])
    await expect(library.getByRole('link', { name: 'Browse' })).toHaveAttribute('href', '/movies')
    const recent = within(canvas.getByRole('region', { name: 'Recently added' }))
    await expect(recent.getByRole('link', { name: 'All movies' })).toHaveAttribute('href', '/movies')
    await expect(recent.getAllByRole('link', { name: /added \d/ }).map((link) => link.getAttribute('href'))).toEqual([
      '/tv/101',
      '/movie/202',
      '/movie/199',
    ])
    await expect(recent.getByRole('link', { name: 'Severance 2022 · added 2 h ago' })).toBeVisible()
  }}
>
  {@render home()}
</Story>

<Story
  name="Issues and library unavailable"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const needs = within(canvas.getByRole('region', { name: 'Needs you' }))
    await expect(await needs.findByRole('status')).toHaveTextContent(/Issues could not be listed\..*Database is offline/)
    await expect(canvas.queryByText(/all clear|Nothing needs you|things? to look at/)).toBeNull()
    await expect(needs.queryByText(/\d+ items?/)).toBeNull()
    const library = within(canvas.getByRole('region', { name: 'Library' }))
    await expect(await library.findByRole('status')).toHaveTextContent(/Library counts are unavailable\..*Database is offline/)
    await expect(library.queryByRole('definition')).toBeNull()
    const recent = within(canvas.getByRole('region', { name: 'Recently added' }))
    await expect(await recent.findByText(/Database is offline/)).toBeVisible()
    await expect(recent.queryByRole('status')).toBeNull()
    await expect(recent.queryByRole('alert')).toBeNull()
    await expect(recent.queryByText('No titles added yet.')).toBeNull()
  }}
>
  {@render home({ ...empty, issues: unreadable.issues, library: unreadable.library })}
</Story>

<Story
  name="Requests unavailable"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const needs = within(canvas.getByRole('region', { name: 'Needs you' }))
    await expect(await needs.findByRole('status')).toHaveTextContent(/The requests could not be listed\..*Database is offline/)
    await expect(await needs.findByText('Holdovers failed')).toBeVisible()
    await expect(canvas.queryByText(/all clear|Nothing needs you|things? to look at/)).toBeNull()
    await expect(needs.queryByText(/\d+ items?|requests? to approve/)).toBeNull()
  }}
>
  {@render home({ ...populated, requests: unreadable.requests })}
</Story>

<Story
  name="Clear"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByText(/ · all clear$/)).toBeVisible()
    await expect(canvas.getByText('Nothing needs you right now.')).toBeVisible()
  }}
>
  {@render home(empty)}
</Story>

<Story
  name="Phone"
  tags={['!dev']}
  asChild
  globals={phone}
  play={async ({ canvasElement }) => {
    await checkLayout(canvasElement, 390)
    const tabs = within(within(canvasElement).getByRole('navigation', { name: 'Main' }))
    await expect(tabs.getAllByRole('link').map((link) => link.textContent?.trim())).toEqual(['Home', 'Movies', 'Series', 'Downloads'])
    await expect(tabs.getByRole('button', { name: 'More' })).toBeVisible()
  }}
>
  {@render home()}
</Story>
