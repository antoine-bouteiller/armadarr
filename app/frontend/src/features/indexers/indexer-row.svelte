<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'
  import type { Duration } from '@bufbuild/protobuf/wkt'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import IssueDisplay from '@/features/issues/issue-display.svelte'
  import { IndexerFailure, IndexerKind } from '@/gen/armadarr/v1/indexers_pb'
  import type { Indexer, IndexerService, IndexerStats } from '@/gen/armadarr/v1/indexers_pb'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import { dateTimeFormat, numberFormat } from '@/lib/i18n/format'

  interface Props {
    client: Client<typeof IndexerService>
    indexer: Indexer
    issue?: Issue
    onadvanced: () => void
    ontested: () => void
    onupdate: (indexer: Indexer) => void
    stats?: IndexerStats
  }

  const { client, indexer, issue, onadvanced, ontested, onupdate, stats }: Props = $props()
  const id = $props.id()

  const duration = (elapsed?: Duration) => {
    if (elapsed === undefined) {
      return '—'
    }
    const milliseconds = Number(elapsed.seconds) * 1000 + elapsed.nanos / 1_000_000
    return milliseconds < 1000 ? `${Math.round(milliseconds)} ms` : `${(milliseconds / 1000).toFixed(2)} s`
  }

  const missingPasskey = $derived(indexer.kind === IndexerKind.YGG_REBORN && !indexer.hasPasskey)
  const retryAt = $derived(indexer.backoffUntil && timestampDate(indexer.backoffUntil))
  let inBackoff = $state(false)
  let pending = $state<'toggle' | 'test'>()
  let result = $state<{ text: string; failed: boolean }>()

  $effect(() => {
    const deadline = indexer.enabled ? retryAt?.getTime() : undefined
    let timer: ReturnType<typeof setTimeout> | undefined = undefined
    const checkDeadline = () => {
      const remaining = deadline === undefined ? 0 : deadline - Date.now()
      inBackoff = remaining > 0
      if (remaining > 0) {
        // Browser timeouts are limited to a signed 32-bit delay.
        timer = setTimeout(checkDeadline, Math.min(remaining, 2_147_483_647))
      }
    }
    checkDeadline()
    return () => clearTimeout(timer)
  })

  const failures = {
    [IndexerFailure.UNSPECIFIED]: 'Test succeeded',
    [IndexerFailure.BLOCKED]: 'Blocked by the indexer',
    [IndexerFailure.INVALID_RESPONSE]: 'Invalid response',
    [IndexerFailure.RATE_LIMITED]: 'Rate limited',
    [IndexerFailure.UNAUTHORIZED]: 'Unauthorized',
    [IndexerFailure.UNREACHABLE]: 'Unreachable',
  } satisfies Record<IndexerFailure, string>

  const toggle = async (event: Event & { currentTarget: HTMLInputElement }) => {
    const enabled = event.currentTarget.checked
    event.currentTarget.checked = indexer.enabled
    pending = 'toggle'
    result = undefined
    try {
      const response = await client.updateIndexer({ enabled, id: indexer.id })
      if (response.indexer) {
        onupdate(response.indexer)
      }
    } catch {
      result = { failed: true, text: 'Could not change enabled state.' }
    } finally {
      pending = undefined
    }
  }

  const test = async () => {
    pending = 'test'
    result = undefined
    try {
      const { elapsed, failure } = await client.testIndexer({ id: indexer.id })
      result = {
        failed: failure !== IndexerFailure.UNSPECIFIED,
        text: `${failures[failure] ?? 'Test failed'}${elapsed ? ` · ${duration(elapsed)}` : ''}`,
      }
      ontested()
    } catch {
      result = { failed: true, text: 'Could not test this indexer.' }
    } finally {
      pending = undefined
    }
  }

  const facts = $derived([
    ['Queries', stats === undefined ? '—' : numberFormat().format(stats.queries)],
    ['RSS queries', stats === undefined ? '—' : numberFormat().format(stats.rssQueries)],
    ['Grabs', stats === undefined ? '—' : numberFormat().format(stats.grabs)],
    ['Failures', stats === undefined ? '—' : numberFormat().format(stats.failures)],
    ['Avg. response', stats?.meanResponse?.seconds || stats?.meanResponse?.nanos ? duration(stats.meanResponse) : '—'],
  ])
</script>

<li aria-labelledby={id} id="indexer-{indexer.id}" tabindex="-1">
  <div class="main">
    <div class="heading">
      <h2 {id}>{indexer.name}</h2>
      <label class="switch">
        <input
          aria-label="{indexer.name} enabled"
          checked={indexer.enabled}
          disabled={missingPasskey || pending !== undefined}
          onchange={toggle}
          role="switch"
          type="checkbox"
        />
        <span>Enabled</span>
      </label>
    </div>
    <div class="state">
      {#if missingPasskey}
        <Status label="Passkey required" tone="wait" />
      {:else if !indexer.enabled}
        <Status label="Disabled" tone="idle" />
      {:else if inBackoff && retryAt}
        <Status label="In backoff" tone="wait" />
        <span class="hint">Until <time datetime={retryAt.toISOString()}>{dateTimeFormat({ timeStyle: 'medium' }).format(retryAt)}</time></span>
      {:else if issue}
        <Status label="Needs attention" tone="fail" />
      {:else}
        <Status label="Enabled" tone="idle" />
      {/if}
    </div>
    <p class="hint">
      {indexer.kind === IndexerKind.TORZNAB ? 'Torznab · ' : ''}{indexer.kind === IndexerKind.EZTV ? 'Series only' : 'Movies and series'}
    </p>
    <div><Tag>{indexer.lastResort ? 'Last resort' : 'Regular'} · RSS {indexer.rss ? 'on' : 'off'}</Tag></div>
    <div class="actions">
      <Button aria-label="Test {indexer.name}" disabled={missingPasskey || pending !== undefined} onclick={test} size="sm"
        >{pending === 'test' ? 'Testing…' : 'Test'}</Button
      >
      <Button aria-label="Advanced settings for {indexer.name}" disabled={pending !== undefined} onclick={onadvanced} size="sm" variant="ghost"
        >Advanced</Button
      >
    </div>
    {#if result}<p class:error={result.failed} class="hint" role="status">{result.text}</p>{/if}
    {#if issue}<IssueDisplay {issue} here="/indexers" />{/if}
  </div>
  <dl class="facts">
    {#each facts as [label, value] (label)}
      <div>
        <dt>{label}</dt>
        <dd>{value}</dd>
      </div>
    {/each}
  </dl>
</li>

<style>
  li {
    display: flex;
    min-width: 0;
    flex-direction: column;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--surface-1);
    box-shadow: var(--shadow-card);
  }

  .main {
    display: grid;
    flex: 1;
    align-content: start;
    gap: var(--s-2);
    padding: var(--s-4) var(--s-5);
  }

  h2 {
    font: var(--t-title3);
    letter-spacing: var(--t-title3-track);
    overflow-wrap: anywhere;
  }

  .heading,
  .state,
  .actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-1) var(--s-2);
  }

  .heading {
    justify-content: space-between;
  }

  .hint,
  .switch {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .error {
    color: var(--fail);
  }

  .switch {
    display: inline-flex;
    align-items: center;
    gap: var(--s-2);
    cursor: pointer;
  }

  .switch input {
    position: relative;
    appearance: none;
    width: 32px;
    height: 18px;
    margin: 0;
    border: 1px solid var(--line-strong);
    border-radius: var(--r-pill);
    background: var(--surface-3);
  }

  .switch input::before {
    content: '';
    position: absolute;
    inset: 2px auto auto 2px;
    width: 12px;
    height: 12px;
    border-radius: 50%;
    background: var(--text-muted);
  }

  .switch input:checked {
    border-color: var(--accent);
    background: var(--accent);
  }

  .switch input:checked::before {
    transform: translateX(14px);
    background: var(--accent-ink);
  }

  @media (forced-colors: active) {
    .switch input {
      appearance: auto;
    }

    .switch input::before {
      content: none;
    }
  }

  .switch:has(:disabled) {
    opacity: 0.65;
    cursor: not-allowed;
  }

  .facts {
    display: grid;
    grid-template: auto auto / repeat(5, minmax(0, 1fr));
    gap: var(--s-1) var(--s-2);
    padding: var(--s-3) var(--s-5);
    border-top: 1px solid var(--line);
    font: var(--t-footnote);
  }

  .facts div {
    display: grid;
    grid-row: span 2;
    grid-template-rows: subgrid;
    overflow-wrap: anywhere;
  }

  dt {
    color: var(--text-muted);
  }

  dd {
    margin: 0;
    font-variant-numeric: tabular-nums;
    font-weight: 600;
  }
</style>
