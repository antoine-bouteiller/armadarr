<script lang="ts">
  import { timestampDate, timestampMs } from '@bufbuild/protobuf/wkt'
  import type { Timestamp } from '@bufbuild/protobuf/wkt'
  import type { Client } from '@connectrpc/connect'
  import { getAbortSignal, onMount, tick } from 'svelte'

  import TextLink from '@/components/ui/actions/text-link/text-link.svelte'
  import PosterCard from '@/components/ui/data-display/poster-card/poster-card.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { ago } from '@/features/issues/age'
  import { posterUrl } from '@/features/library/poster'
  import { titleHref } from '@/features/library/title-id'
  import { adminRows, inTab } from '@/features/requests/request-list'
  import Shelf from '@/features/requests/shelf.svelte'
  import { DownloadStatus } from '@/gen/armadarr/v1/download_clients_pb'
  import type { DownloadQueueService } from '@/gen/armadarr/v1/download_clients_pb'
  import type { Issue, IssueService } from '@/gen/armadarr/v1/issues_pb'
  import type { LibraryService } from '@/gen/armadarr/v1/library_pb'
  import type { MediaRequest, RequestAdminService } from '@/gen/armadarr/v1/requests_pb'
  import type { SystemService } from '@/gen/armadarr/v1/system_pb'
  import { WatchQueue } from '@/lib/client/watch-queue.svelte'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { dateTimeFormat, numberFormat } from '@/lib/i18n/format'
  import { m } from '@/lib/paraglide/messages'

  import DownloadsPanel from './downloads-panel.svelte'
  import NeedsYou from './needs-you.svelte'
  import { queueRows } from './queue-rows'
  import ServerPanel from './server-panel.svelte'

  interface Props {
    downloadQueue: Client<typeof DownloadQueueService>
    issues: Client<typeof IssueService>
    library: Client<typeof LibraryService>
    oncount?: (count: number) => void
    requests: Client<typeof RequestAdminService>
    system: Client<typeof SystemService>
  }
  const { downloadQueue, issues, library, requests, system, oncount }: Props = $props()
  const overview = $derived(library.getLibraryOverview({}, { signal: getAbortSignal() }))
  const queue = $derived(new WatchQueue(downloadQueue))
  let open = $state.raw<Issue[]>()
  let pending = $state.raw<MediaRequest[]>()
  let failures = $state<string[]>([])
  const time = (stamp?: Timestamp) => (stamp ? timestampMs(stamp) : 0)

  onMount(() => {
    const controller = new AbortController()
    const { signal } = controller
    const failed = (source: string) => (error: unknown) => {
      if (!signal.aborted) {
        failures.push(`${source} ${connectMessage(error)}`)
      }
    }
    void issues.listIssues({}, { signal }).then(({ issues: listed }) => {
      open = listed.filter((issue) => !issue.dismissedAt).toSorted((first, second) => time(second.firstSeenAt) - time(first.firstSeenAt))
    }, failed(m.issues_list_failed()))
    void requests.listRequests({}, { signal }).then(({ requests: listed }) => {
      pending = inTab(adminRows(listed), 'pending')
        .map(({ request }) => request)
        .toSorted((first, second) => time(first.requestedAt) - time(second.requestedAt))
      oncount?.(pending.length)
    }, failed(m.requests_unreadable()))
    void queue.watch(signal)
    return () => controller.abort()
  })

  const rows = $derived(queueRows(queue.queues.values()))
  let dashboard: HTMLDivElement | undefined = undefined
  // A keyed DOM move can blur the link. Restore it only if it survived and focus wasn't moved elsewhere.
  $effect.pre(() => {
    void rows
    const link = document.activeElement
    if (!(link instanceof HTMLAnchorElement) || !dashboard?.contains(link)) {
      return
    }
    void tick().then(() => {
      if (link.isConnected && document.activeElement === document.body) {
        link.focus({ preventScroll: true })
      }
    })
  })
  const live = $derived(rows.filter((row) => row.connected))
  const problems = $derived([
    ...rows.filter(({ item }) => item.status === DownloadStatus.FAILED),
    ...rows.filter(({ item }) => item.status === DownloadStatus.STALLED),
  ])
  const count = $derived(open && pending && queue.loaded ? open.length + problems.length + (pending.length ? 1 : 0) : undefined)
  const today = dateTimeFormat({ day: 'numeric', month: 'long', weekday: 'long' }).format(new Date())
</script>

<svelte:head><title>{m.nav_page_title({ name: m.nav_home() })}</title></svelte:head>

<header>
  <h1>{m.nav_home()}</h1>
  <p class="lede">{today}{count === undefined ? '' : ` · ${count ? m.home_things({ count }) : m.home_all_clear()}`}</p>
</header>
<div class="dashboard" bind:this={dashboard}>
  <NeedsYou {count} {failures} issues={open} {pending} {problems} />
  <div class="side">
    <DownloadsPanel history={queue.speedHistory} rows={live} loaded={queue.loaded} />
    <ServerPanel client={system} />
    <Panel title={m.nav_library()}>
      {#snippet actions()}<TextLink href="/movies">{m.home_browse()}</TextLink>{/snippet}
      {#await overview}<Skeleton width="70%" />
      {:then totals}
        <dl class="facts">
          <div>
            <dt><a href="/movies">{m.nav_movies()}</a></dt>
            <dd>{numberFormat().format(totals.movieCount)}</dd>
          </div>
          <div>
            <dt><a href="/series">{m.nav_series()}</a></dt>
            <dd>{numberFormat().format(totals.seriesCount)}</dd>
          </div>
          <div>
            <dt><a href="/series">{m.home_episodes()}</a></dt>
            <dd>{numberFormat().format(totals.episodeCount)}</dd>
          </div>
        </dl>
      {:catch error}<Banner
          ><p><b>{m.home_counts_unavailable()}</b></p>
          <p>{connectMessage(error)}</p></Banner
        >{/await}
    </Panel>
  </div>
</div>
<Shelf heading={m.home_recently_added()}>
  {#snippet actions()}<TextLink href="/movies">{m.home_all_movies()}</TextLink>{/snippet}
  {#await overview}<Skeleton />
  {:then totals}
    {#each totals.recentlyAdded as title (`${title.kind}:${title.id}`)}
      {@const added = title.addedAt ? m.home_added({ age: ago(timestampDate(title.addedAt)) }) : ''}
      <PosterCard
        href={titleHref(title.kind, title.tmdbId)}
        meta={[title.year || '', added].filter(Boolean).join(' · ')}
        src={posterUrl(title.posterPath)}
        title={title.title}
      />
    {:else}<p>{m.home_empty_shelf()}</p>{/each}
  {:catch error}<p class="shelf-error">{m.home_titles_unavailable()} {connectMessage(error)}</p>{/await}
</Shelf>

<style>
  h1 {
    font: var(--t-title1);
    letter-spacing: var(--t-title1-track);
  }
  .facts {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    padding: var(--s-4) var(--s-5);
    gap: var(--s-4);
  }
  dt {
    font: var(--t-footnote);
    color: var(--text-muted);
  }
  dt a:hover {
    text-decoration: underline;
  }
  dd {
    font: var(--t-title3);
  }
  .shelf-error {
    color: var(--text-muted);
  }
  .lede {
    margin-top: var(--s-2);
    color: var(--text-muted);
  }
  .dashboard,
  .side {
    display: grid;
    gap: var(--s-5);
  }
  .dashboard {
    align-items: start;
    grid-template-columns: minmax(0, 1.6fr) minmax(320px, 1fr);
    margin: var(--s-6) 0 var(--s-10);
  }
  @media (max-width: 1100px) {
    .dashboard {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  @media (max-width: 860px) {
    h1 {
      font: var(--t-title2);
      letter-spacing: var(--t-title2-track);
    }
  }
</style>
