<script lang="ts">
  import { timestampMs } from '@bufbuild/protobuf/wkt'

  import TextLink from '@/components/ui/actions/text-link/text-link.svelte'
  import ProgressBar from '@/components/ui/data-display/progress-bar/progress-bar.svelte'
  import Sparkline from '@/components/ui/data-display/sparkline/sparkline.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { formatBytes, formatEta } from '@/features/downloads/format'
  import { downloadStatus } from '@/features/downloads/status'
  import { DownloadStatus } from '@/gen/armadarr/v1/download_clients_pb'
  import type { DownloadItem } from '@/gen/armadarr/v1/download_clients_pb'
  import { m } from '@/lib/paraglide/messages'

  import type { QueueRow } from './queue-rows'

  const { history, rows, loaded }: { history: readonly bigint[]; rows: QueueRow[]; loaded: boolean } = $props()
  const downloading = $derived(rows.filter(({ item }) => item.status === DownloadStatus.DOWNLOADING).length)
  const time = (item: DownloadItem) => (item.addedAt ? timestampMs(item.addedAt) : 0)
  const newest = $derived(
    rows
      .filter(({ item }) => [DownloadStatus.DOWNLOADING, DownloadStatus.CHECKING, DownloadStatus.QUEUED].includes(item.status))
      .toSorted((first, second) => time(second.item) - time(first.item))
      .slice(0, 4)
  )
  const latest = $derived(history.at(-1))
</script>

<Panel title={m.nav_downloads()}>
  {#snippet actions()}<TextLink href="/downloads">{m.home_open()}</TextLink>{/snippet}
  <div class="wake">
    {#if loaded}
      <div class="figure">
        <strong>{latest === undefined ? '—' : `${formatBytes(latest)}/s`}</strong><span>· {m.home_downloading({ count: downloading })}</span>
      </div>
      <Sparkline aria-label={m.home_speed_chart()} values={history.map(Number)} capacity={60} />
      <div class="axis"><span>{m.home_two_minutes()}</span><span>{m.home_now()}</span></div>
    {:else}
      <Skeleton width="45%" />
    {/if}
  </div>
  {#if newest.length}
    <ul>
      {#each newest as { key, item } (key)}
        {@const status = downloadStatus(item.status)}
        {@const eta = item.status === DownloadStatus.DOWNLOADING ? formatEta(item.eta) : ''}
        <li>
          <a href="/downloads">
            <b>{item.name}</b><span>{eta ? m.home_time_left({ eta }) : status.label} · {Math.round(item.progress * 100)}%</span>
            <div class="progress">
              <ProgressBar aria-label={m.downloads_progress_label({ name: item.name })} size="sm" tone={status.tone} value={item.progress} />
            </div>
          </a>
        </li>
      {/each}
    </ul>
  {/if}
</Panel>

<style>
  .wake {
    display: grid;
    gap: var(--s-2);
    padding: var(--s-5);
  }
  .figure {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s-2);
  }
  strong {
    font: var(--t-stat);
    letter-spacing: -0.03em;
  }
  span {
    color: var(--text-muted);
    font: var(--t-footnote);
  }
  .axis {
    display: flex;
    justify-content: space-between;
  }
  li + li {
    border-top: 1px solid var(--line);
  }
  a {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s-2) var(--s-3);
    padding: var(--s-3) var(--s-5);
  }
  b {
    font: var(--t-subhead);
    font-weight: 600;
    text-overflow: ellipsis;
    overflow: hidden;
    white-space: nowrap;
  }
  a:hover b {
    text-decoration: underline;
  }
  .progress {
    grid-column: 1 / -1;
  }
</style>
