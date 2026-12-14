<script module lang="ts">
  import type { DownloadItem } from '@/gen/armadarr/v1/download_clients_pb'

  export interface DownloadRow {
    clientId: number
    clientName: string
    item: DownloadItem
    /** Its client is unreachable, so the item is the last one known and cannot be changed. */
    stale: boolean
  }

  export const rowKey = (row: DownloadRow) => `${row.clientId}/${row.item.id}`
</script>

<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import type { Snippet } from 'svelte'

  import Info from '@/components/ui/data-display/icons/info.svelte'
  import ProgressBar from '@/components/ui/data-display/progress-bar/progress-bar.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Table from '@/components/ui/data-display/table/table.svelte'
  import type { TableColumn } from '@/components/ui/data-display/table/table.svelte'
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import TruncatedText from '@/components/ui/data-display/truncated-text/truncated-text.svelte'
  import Tooltip from '@/components/ui/overlays/tooltip/tooltip.svelte'
  import type { LibraryService } from '@/gen/armadarr/v1/library_pb'
  import { numberFormat } from '@/lib/i18n/format'
  import { m } from '@/lib/paraglide/messages'

  import DownloadMatch from './download-match.svelte'
  import { formatBytes, formatEta, formatPeers, formatSpeed } from './format'
  import { downloadStatus } from './status'

  interface Props {
    empty: Snippet
    importIssues: Snippet<[DownloadRow]>
    library: Client<typeof LibraryService>
    loading: boolean
    rows: DownloadRow[]
    selected: string[]
    showClient: boolean
    target?: string
  }

  let { empty, importIssues, library, loading, rows, selected = $bindable(), showClient, target }: Props = $props()

  const columns = $derived<TableColumn[]>([
    { key: 'name', label: m.common_name(), stacked: 'full', width: 'fill' },
    ...(showClient ? [{ key: 'client', label: m.downloads_client() } satisfies TableColumn] : []),
    { key: 'progress', label: m.downloads_column_progress(), stacked: 'full' },
    { key: 'status', label: m.downloads_column_status() },
    { align: 'end', key: 'size', label: m.downloads_column_size() },
    { align: 'end', key: 'peers', label: m.downloads_column_peers(), stackedLabel: true },
    { align: 'end', key: 'speed', label: m.downloads_column_speed() },
    { align: 'end', key: 'eta', label: m.downloads_column_eta(), stackedLabel: true },
  ])
</script>

<!-- Renders nothing for zero values, so an empty cell stays :empty and the stacked layout hides it. -->
{#snippet stats(list: { arrow: string; label: (inputs: { value: string }) => string; tone?: string; value: string }[])}
  {#each list.filter((stat) => stat.value !== '') as stat (stat.arrow)}
    <span aria-label={stat.label({ value: stat.value })} class={['stat', stat.tone]} role="img">{stat.arrow} {stat.value}</span>
  {/each}
{/snippet}

{#snippet cell(row: DownloadRow, column: TableColumn)}
  {@const item = row.item}
  {@const presentation = downloadStatus(item.status)}
  {#if column.key === 'name'}
    {@const marked = target === rowKey(row)}
    <div class="line">
      <div
        aria-current={marked ? 'location' : undefined}
        class="title"
        class:marked
        tabindex="-1"
        {@attach (title) => {
          if (marked) title.focus()
        }}
      >
        {#if item.link}
          <DownloadMatch {library} link={item.link} />
        {:else}
          <TruncatedText text={item.name} />
        {/if}
      </div>
      {#if item.link}
        <span class="release">
          <Tooltip>
            <Info aria-label={m.downloads_torrent_name()} size="sm" />
            {#snippet content()}<span class="release-name">{item.name}</span>{/snippet}
          </Tooltip>
        </span>
      {/if}
      {#if item.category}<Tag>{item.category}</Tag>{/if}
      {#if item.link?.imported}<Tag>{m.downloads_imported()}</Tag>{/if}
    </div>
    {#if item.message}<div class="message">{item.message}</div>{/if}
    {@render importIssues(row)}
  {:else if column.key === 'client'}
    {row.clientName}
  {:else if column.key === 'progress'}
    <div class="progress">
      <div class="bar">
        <ProgressBar
          aria-label={m.downloads_progress_label({ name: item.name })}
          tone={presentation.tone === 'idle' ? undefined : presentation.tone}
          value={item.progress}
        />
      </div>
      <span class="percent">{numberFormat({ maximumFractionDigits: 0, style: 'percent' }).format(Math.round(item.progress * 100) / 100)}</span>
    </div>
  {:else if column.key === 'status'}
    <Status detail={row.stale ? m.downloads_last_known_state() : undefined} label={presentation.label} tone={presentation.tone} />
  {:else if column.key === 'size'}
    {formatBytes(item.sizeBytes)}
  {:else if column.key === 'peers'}
    {@render stats([
      { arrow: '↑', label: m.downloads_seeders, tone: 'seeders', value: formatPeers(item.connectedSeeders, item.seeders) },
      { arrow: '↓', label: m.downloads_leechers, tone: 'leechers', value: formatPeers(item.connectedLeechers, item.leechers) },
    ])}
  {:else if column.key === 'speed'}
    {@render stats([
      { arrow: '↓', label: m.downloads_download_speed, value: formatSpeed(item.downloadSpeed) },
      { arrow: '↑', label: m.downloads_upload_speed, value: formatSpeed(item.uploadSpeed) },
    ])}
  {:else if column.key === 'eta'}
    {formatEta(item.eta)}
  {/if}
{/snippet}

<Table
  aria-label={m.downloads_title()}
  bind:selected
  {cell}
  {columns}
  {empty}
  isSelectable={(row) => !row.stale}
  {loading}
  rowLabel={(row) => row.item.name}
  {rowKey}
  {rows}
/>

<style>
  /* Baseline keeps the tags on the title's line when episode codes add a second one. */
  .line {
    display: flex;
    align-items: baseline;
    gap: var(--s-2);
    min-width: 0;
  }

  .line > :global(*:not(.title)) {
    flex: none;
  }

  .title {
    min-width: 0;
    color: var(--text);
    font-weight: 600;
  }

  .marked {
    border-radius: var(--r-btn);
    background: var(--accent-soft);
  }

  .message {
    margin-top: 3px;
    color: var(--fail);
    font: var(--t-footnote);
  }

  .release {
    display: inline-flex;
    align-self: flex-start;
    align-items: center;
    height: 1lh;
    color: var(--text-faint);
  }

  .release-name {
    overflow-wrap: anywhere;
    white-space: normal;
  }

  .stat {
    white-space: nowrap;
  }

  .stat + .stat {
    margin-left: var(--s-2);
  }

  .seeders {
    color: var(--ok);
  }

  .leechers {
    color: var(--fail);
  }

  .progress {
    display: flex;
    align-items: center;
    gap: var(--s-2);
    min-width: 140px;
  }

  .bar {
    flex: 1;
  }

  .percent {
    width: 38px;
    color: var(--text-muted);
    font: var(--t-footnote);
    text-align: right;
  }
</style>
