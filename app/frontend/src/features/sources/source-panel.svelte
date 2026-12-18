<script lang="ts" generics="Item extends { id: number }, Stats">
  import type { Client } from '@connectrpc/connect'
  import type { Snippet } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { Issue, IssueService } from '@/gen/armadarr/v1/issues_pb'
  import { m } from '@/lib/paraglide/messages'

  import PeriodSelector from './period-selector.svelte'
  import type { Period } from './period-selector.svelte'

  interface Props {
    description: string
    footer?: Snippet<[refresh: () => void]>
    issues?: Client<typeof IssueService>
    issueScope: (id: number) => string
    issueSource: string
    listError: string
    listRetry: string
    loadItems: (signal: AbortSignal) => Promise<Item[]>
    loadStats: (days: number, signal: AbortSignal) => Promise<Map<number, Stats>>
    row: Snippet<[item: Item, stats: Stats | undefined, issue: Issue | undefined, id: string, update: (item: Item) => void, refresh: () => void]>
    statsError: string
    target?: string
    title: string
  }

  const { description, footer, issues, issueScope, issueSource, listError, listRetry, loadItems, loadStats, row, statsError, target, title }: Props =
    $props()
  const id = $props.id()
  const rowId = (itemId: number) => `${id}-source-${itemId}`
  let days = $state<Period>('7')
  let listed = $state.raw<Item[]>()
  let stats = $state.raw<{ period: Period; byId: Map<number, Stats> }>()
  let listFailed = $state(false)
  let statsFailed = $state(false)
  let listRevision = $state(0)
  let statsRevision = $state(0)
  let reported = $state.raw(new Map<string, Issue>())
  let focusedTarget: string | undefined = undefined

  const update = (item: Item) => {
    listed = listed?.map((previous) => (previous.id === item.id ? item : previous))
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
    const source = issueSource
    listFailed = false
    void loadItems(signal).then(
      (items) => {
        if (!signal.aborted) {
          listed = items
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
          reported = new Map(active.filter((issue) => issue.source === source).map((issue) => [issue.scope, issue]))
        }
      },
      () => undefined
    )
    return () => controller.abort()
  })

  $effect(() => {
    if (!target) {
      focusedTarget = undefined
    } else if (target !== focusedTarget) {
      const match = listed?.find((item) => String(item.id) === target)
      const element = match && document.getElementById(rowId(match.id))
      if (element) {
        element.focus()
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
    void loadStats(Number(period), signal).then(
      (byId) => {
        if (!signal.aborted) {
          stats = { byId, period }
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

<Panel {description} {title}>
  <div class="body">
    <PeriodSelector bind:value={days} />
    {#if listFailed}
      <Banner>{listError}</Banner>
      <div><Button onclick={() => (listRevision += 1)} size="sm">{listRetry}</Button></div>
    {:else if listed === undefined}
      <div aria-busy="true"><Skeleton width="60%" /></div>
    {/if}
    {#if statsFailed}
      <Banner>{statsError}</Banner>
      <div><Button onclick={() => (statsRevision += 1)} size="sm">{m.sources_retry_stats()}</Button></div>
    {/if}
    {#if listed !== undefined}
      <ul class="grid" role="list">
        {#each listed as item (item.id)}
          {@render row(
            item,
            stats?.period === days ? stats.byId.get(item.id) : undefined,
            reported.get(issueScope(item.id)),
            rowId(item.id),
            update,
            refresh
          )}
        {/each}
      </ul>
      {@render footer?.(refresh)}
    {/if}
  </div>
</Panel>

<style>
  .body,
  .grid {
    display: grid;
    gap: var(--s-4);
  }

  .body {
    padding: var(--s-4) var(--s-5);
  }

  .grid {
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 400px), 1fr));
  }
</style>
