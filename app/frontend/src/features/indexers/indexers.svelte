<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import SegmentedControl from '@/components/ui/actions/segmented-control/segmented-control.svelte'
  import Add from '@/components/ui/data-display/icons/add.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import PageTitle from '@/components/ui/layout/page-title/page-title.svelte'
  import type { Indexer, IndexerService, IndexerStats } from '@/gen/armadarr/v1/indexers_pb'
  import type { Issue, IssueService } from '@/gen/armadarr/v1/issues_pb'
  import { m } from '@/lib/paraglide/messages'

  import IndexerDialog from './indexer-dialog.svelte'
  import IndexerRow from './indexer-row.svelte'

  interface Props {
    client: Client<typeof IndexerService>
    issues?: Client<typeof IssueService>
    target?: string
  }

  const { client, issues, target }: Props = $props()
  const periods = [
    { label: m.indexers_period_days({ count: 1 }), value: '1' },
    { label: m.indexers_period_days({ count: 7 }), value: '7' },
    { label: m.indexers_period_days({ count: 30 }), value: '30' },
    { label: m.indexers_period_days({ count: 90 }), value: '90' },
  ] as const
  let days = $state<(typeof periods)[number]['value']>('7')
  let listed = $state.raw<Indexer[]>()
  let stats = $state.raw<{ period: typeof days; byId: Map<number, IndexerStats> }>()
  let listFailed = $state(false)
  let statsFailed = $state(false)
  let listRevision = $state(0)
  let statsRevision = $state(0)
  let draft = $state.raw<{ indexer?: Indexer }>()
  let reported = $state.raw(new Map<string, Issue>())
  let focusedTarget: string | undefined = undefined

  const updated = (indexer: Indexer) => {
    listed = listed?.map((row) => (row.id === indexer.id ? indexer : row))
    listRevision += 1
  }

  const refresh = () => {
    listRevision += 1
    statsRevision += 1
  }

  $effect(() => {
    void listRevision
    const controller = new AbortController()
    const { signal } = controller
    listFailed = false
    void client.listIndexers({}, { signal }).then(
      ({ indexers }) => {
        if (!signal.aborted) {
          listed = indexers
        }
      },
      () => {
        if (!signal.aborted) {
          listFailed = true
        }
      }
    )
    void issues?.listIssues({}, { signal }).then(
      ({ issues: active }) => {
        if (!signal.aborted) {
          reported = new Map(active.filter((issue) => issue.source === 'indexers.calls').map((issue) => [issue.scope, issue]))
        }
      },
      () => undefined
    )
    return () => controller.abort()
  })

  $effect(() => {
    if (!target) {
      focusedTarget = undefined
    } else if (target !== focusedTarget && listed?.some(({ id }) => String(id) === target)) {
      const row = document.getElementById(`indexer-${target}`)
      if (row) {
        row.focus()
        focusedTarget = target
      }
    }
  })

  $effect(() => {
    void statsRevision
    const period = days
    const controller = new AbortController()
    const { signal } = controller
    statsFailed = false
    void client.getIndexerStats({ days: Number(period) }, { signal }).then(
      ({ stats: results }) => {
        if (!signal.aborted) {
          stats = { byId: new Map(results.map((result) => [result.indexerId, result])), period }
        }
      },
      () => {
        if (!signal.aborted) {
          statsFailed = true
        }
      }
    )
    return () => controller.abort()
  })
</script>

<header>
  <PageTitle>{m.indexers_title()}</PageTitle>
  <p>{m.indexers_intro()}</p>
</header>
<div class="period">
  <span>{m.indexers_period()}</span>
  <SegmentedControl aria-label={m.indexers_period()} options={periods} bind:value={days} />
</div>
{#if listFailed}
  <Banner>{m.indexers_list_failed()}</Banner>
  <Button onclick={() => (listRevision += 1)} size="sm">{m.indexers_retry_list()}</Button>
{:else if listed === undefined}
  <div aria-busy="true"><Skeleton width="60%" /></div>
{/if}
{#if statsFailed}
  <Banner>{m.indexers_stats_failed()}</Banner>
  <Button onclick={() => (statsRevision += 1)} size="sm">{m.indexers_retry_stats()}</Button>
{/if}
{#if listed !== undefined}
  <ul class="grid" role="list">
    {#each listed as indexer (indexer.id)}
      <IndexerRow
        {client}
        {indexer}
        issue={reported.get(String(indexer.id))}
        onadvanced={() => (draft = { indexer })}
        ontested={refresh}
        onupdate={updated}
        stats={stats?.period === days ? stats.byId.get(indexer.id) : undefined}
      />
    {/each}
  </ul>
  <div class="add"><Button onclick={() => (draft = {})}><Add size="sm" />{m.indexers_add_torznab()}</Button></div>
{/if}

{#if draft}
  <IndexerDialog {client} indexer={draft.indexer} onchange={refresh} onclose={() => (draft = undefined)} />
{/if}

<style>
  header {
    margin-bottom: var(--s-5);
  }

  header p {
    margin-top: var(--s-1);
    color: var(--text-muted);
  }

  .period {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2) var(--s-3);
    margin-bottom: var(--s-4);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .period :global(.group) {
    width: min(100%, 280px);
  }

  .add {
    margin-top: var(--s-4);
  }

  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 400px), 1fr));
    gap: var(--s-4);
  }
</style>
