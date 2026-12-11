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
  import { dateTimeFormat, fixedNumber, numberFormat } from '@/lib/i18n/format'
  import { m } from '@/lib/paraglide/messages'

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
    return milliseconds < 1000 ? `${Math.round(milliseconds)} ms` : `${fixedNumber(milliseconds / 1000, 2)} s`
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

  const failureLabel = (failure: IndexerFailure) => {
    switch (failure) {
      case IndexerFailure.UNSPECIFIED: {
        return m.indexers_test_succeeded()
      }
      case IndexerFailure.BLOCKED: {
        return m.indexers_failure_blocked()
      }
      case IndexerFailure.INVALID_RESPONSE: {
        return m.indexers_failure_invalid_response()
      }
      case IndexerFailure.RATE_LIMITED: {
        return m.indexers_failure_rate_limited()
      }
      case IndexerFailure.UNAUTHORIZED: {
        return m.indexers_failure_unauthorized()
      }
      case IndexerFailure.UNREACHABLE: {
        return m.indexers_failure_unreachable()
      }
      default: {
        return m.indexers_test_failed()
      }
    }
  }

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
      result = { failed: true, text: m.indexers_toggle_failed() }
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
        text: elapsed ? m.indexers_test_timed({ duration: duration(elapsed), result: failureLabel(failure) }) : failureLabel(failure),
      }
      ontested()
    } catch {
      result = { failed: true, text: m.indexers_test_error() }
    } finally {
      pending = undefined
    }
  }

  const facts = $derived([
    [m.indexers_stat_queries(), stats === undefined ? '—' : numberFormat().format(stats.queries)],
    [m.indexers_stat_rss_queries(), stats === undefined ? '—' : numberFormat().format(stats.rssQueries)],
    [m.indexers_stat_grabs(), stats === undefined ? '—' : numberFormat().format(stats.grabs)],
    [m.indexers_stat_failures(), stats === undefined ? '—' : numberFormat().format(stats.failures)],
    [m.indexers_stat_response(), stats?.meanResponse?.seconds || stats?.meanResponse?.nanos ? duration(stats.meanResponse) : '—'],
  ])
</script>

<li aria-labelledby={id} id="indexer-{indexer.id}" tabindex="-1">
  <div class="main">
    <div class="heading">
      <h2 {id}>{indexer.name}</h2>
      <label class="switch">
        <input
          aria-label={m.indexers_enabled_aria({ name: indexer.name })}
          checked={indexer.enabled}
          disabled={missingPasskey || pending !== undefined}
          onchange={toggle}
          role="switch"
          type="checkbox"
        />
        <span>{m.indexers_enabled()}</span>
      </label>
    </div>
    <div class="state">
      {#if missingPasskey}
        <Status label={m.indexers_passkey_required()} tone="wait" />
      {:else if !indexer.enabled}
        <Status label={m.indexers_disabled()} tone="idle" />
      {:else if inBackoff && retryAt}
        <Status label={m.indexers_in_backoff()} tone="wait" />
        <span class="hint"
          >{m.indexers_until()} <time datetime={retryAt.toISOString()}>{dateTimeFormat({ timeStyle: 'medium' }).format(retryAt)}</time></span
        >
      {:else if issue}
        <Status label={m.indexers_needs_attention()} tone="fail" />
      {:else}
        <Status label={m.indexers_enabled()} tone="idle" />
      {/if}
    </div>
    <p class="hint">
      {indexer.kind === IndexerKind.TORZNAB ? 'Torznab · ' : ''}{indexer.kind === IndexerKind.EZTV
        ? m.indexers_series_only()
        : m.indexers_movies_and_series()}
    </p>
    <div><Tag>{m.indexers_tier({ lastResort: indexer.lastResort ? 'true' : 'false', rss: indexer.rss ? 'true' : 'false' })}</Tag></div>
    <div class="actions">
      <Button aria-label={m.indexers_test_aria({ name: indexer.name })} disabled={missingPasskey || pending !== undefined} onclick={test} size="sm"
        >{pending === 'test' ? m.indexers_testing() : m.indexers_test()}</Button
      >
      <Button
        aria-label={m.indexers_advanced_aria({ name: indexer.name })}
        disabled={pending !== undefined}
        onclick={onadvanced}
        size="sm"
        variant="ghost">{m.indexers_advanced()}</Button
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
