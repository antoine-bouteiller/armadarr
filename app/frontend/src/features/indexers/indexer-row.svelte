<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import { formatCount, formatDuration } from '@/features/sources/format'
  import SourceRow from '@/features/sources/source-row.svelte'
  import { IndexerFailure, IndexerKind } from '@/gen/armadarr/v1/indexers_pb'
  import type { Indexer, IndexerService, IndexerStats } from '@/gen/armadarr/v1/indexers_pb'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import { m } from '@/lib/paraglide/messages'

  import { failureLabel } from './failure-label'

  interface Props {
    client: Client<typeof IndexerService>
    id: string
    indexer: Indexer
    issue?: Issue
    onadvanced: () => void
    ontested: () => void
    onupdate: (indexer: Indexer) => void
    stats?: IndexerStats
  }

  const { client, id, indexer, issue, onadvanced, ontested, onupdate, stats }: Props = $props()
  const mean = $derived(stats?.meanResponse)
  const facts = $derived<[string, string][]>([
    [m.indexers_stat_queries(), formatCount(stats?.queries)],
    [m.indexers_stat_rss_queries(), formatCount(stats?.rssQueries)],
    [m.indexers_stat_grabs(), formatCount(stats?.grabs)],
    [m.sources_stat_failures(), formatCount(stats?.failures)],
    [m.sources_stat_response(), mean?.seconds || mean?.nanos ? formatDuration(mean) : '—'],
  ])

  const toggle = async (enabled: boolean) => {
    const { indexer: updated } = await client.updateIndexer({ enabled, id: indexer.id })
    if (updated) {
      onupdate(updated)
    }
  }

  const test = async () => {
    const { elapsed, failure } = await client.testIndexer({ id: indexer.id })
    ontested()
    return { elapsed, failure: failure === IndexerFailure.UNSPECIFIED ? undefined : (failureLabel(failure) ?? m.sources_test_failed()) }
  }
</script>

<SourceRow
  backoffUntil={indexer.backoffUntil}
  enabled={indexer.enabled}
  errorMessage={(_, action) => (action === 'test' ? m.indexers_test_error() : m.sources_toggle_failed())}
  {facts}
  here="/settings/indexers"
  {id}
  {issue}
  name={indexer.name}
  {onadvanced}
  ontest={test}
  ontoggle={toggle}
  prerequisite={indexer.kind === IndexerKind.YGG_REBORN && !indexer.hasPasskey ? m.indexers_passkey_required() : undefined}
>
  {#snippet details()}
    <p class="hint">
      {indexer.kind === IndexerKind.TORZNAB ? 'Torznab · ' : ''}{indexer.kind === IndexerKind.EZTV
        ? m.indexers_series_only()
        : m.indexers_movies_and_series()}
    </p>
    <div><Tag>{m.indexers_tier({ lastResort: indexer.lastResort ? 'true' : 'false', rss: indexer.rss ? 'true' : 'false' })}</Tag></div>
  {/snippet}
</SourceRow>

<style>
  .hint {
    color: var(--text-muted);
    font: var(--t-footnote);
  }
</style>
