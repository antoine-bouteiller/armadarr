<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Add from '@/components/ui/data-display/icons/add.svelte'
  import SourcePanel from '@/features/sources/source-panel.svelte'
  import type { Indexer, IndexerService } from '@/gen/armadarr/v1/indexers_pb'
  import type { IssueService } from '@/gen/armadarr/v1/issues_pb'
  import { m } from '@/lib/paraglide/messages'

  import IndexerDialog from './indexer-dialog.svelte'
  import IndexerRow from './indexer-row.svelte'

  interface Props {
    client: Client<typeof IndexerService>
    issues?: Client<typeof IssueService>
    target?: string
  }

  const { client, issues, target }: Props = $props()
  let draft = $state.raw<{ indexer?: Indexer }>()

  const loadItems = async (signal: AbortSignal) => {
    const { indexers } = await client.listIndexers({}, { signal })
    return indexers
  }
  const loadStats = async (days: number, signal: AbortSignal) => {
    const { stats } = await client.getIndexerStats({ days }, { signal })
    return new Map(stats.map((stat) => [stat.indexerId, stat]))
  }
</script>

<SourcePanel
  description={m.indexers_intro()}
  issueScope={String}
  issueSource="indexers.calls"
  {issues}
  listError={m.indexers_list_failed()}
  listRetry={m.indexers_retry_list()}
  {loadItems}
  {loadStats}
  statsError={m.indexers_stats_failed()}
  {target}
  title={m.nav_indexers()}
>
  {#snippet row(indexer, stats, issue, id, update, refresh)}
    <IndexerRow {client} {id} {indexer} {issue} onadvanced={() => (draft = { indexer })} ontested={refresh} onupdate={update} {stats} />
  {/snippet}
  {#snippet footer(refresh)}
    <div>
      <Button onclick={() => (draft = {})}><Add size="sm" />{m.indexers_add_torznab()}</Button>
    </div>
    {#if draft}
      <IndexerDialog {client} indexer={draft.indexer} onchange={refresh} onclose={() => (draft = undefined)} />
    {/if}
  {/snippet}
</SourcePanel>
