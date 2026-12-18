<script lang="ts">
  import type { Duration, Timestamp } from '@bufbuild/protobuf/wkt'
  import type { Snippet } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import IssueDisplay from '@/features/issues/issue-display.svelte'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import { m } from '@/lib/paraglide/messages'

  import { formatDuration } from './format'
  import SourceStatus from './source-status.svelte'

  interface Props {
    backoffUntil?: Timestamp
    details?: Snippet
    enabled: boolean
    errorMessage: (error: unknown, action: 'toggle' | 'test') => string
    facts: readonly (readonly [string, string])[]
    here: string
    id: string
    issue?: Issue
    name: string
    onadvanced?: () => void
    ontest: () => Promise<{ elapsed?: Duration; failure?: string }>
    ontoggle: (enabled: boolean) => Promise<void>
    prerequisite?: string
    quotaUntil?: Timestamp
  }

  const {
    backoffUntil,
    details,
    enabled,
    errorMessage,
    facts,
    here,
    id,
    issue,
    name,
    onadvanced,
    ontest,
    ontoggle,
    prerequisite,
    quotaUntil,
  }: Props = $props()
  const titleId = $props.id()
  let pending = $state<'toggle' | 'test'>()
  let result = $state<{ text: string; failed: boolean }>()
  const disabled = $derived(prerequisite !== undefined || pending !== undefined)

  const toggle = async (event: Event & { currentTarget: HTMLInputElement }) => {
    const next = event.currentTarget.checked
    event.currentTarget.checked = enabled
    pending = 'toggle'
    result = undefined
    try {
      await ontoggle(next)
    } catch (error) {
      result = { failed: true, text: errorMessage(error, 'toggle') }
    } finally {
      pending = undefined
    }
  }

  const test = async () => {
    pending = 'test'
    result = undefined
    try {
      const { elapsed, failure } = await ontest()
      const label = failure ?? m.sources_test_succeeded()
      result = {
        failed: failure !== undefined,
        text: elapsed ? m.sources_test_timed({ duration: formatDuration(elapsed), result: label }) : label,
      }
    } catch (error) {
      result = { failed: true, text: errorMessage(error, 'test') }
    } finally {
      pending = undefined
    }
  }
</script>

<li aria-labelledby={titleId} {id} tabindex="-1">
  <div class="main">
    <div class="heading">
      <h3 id={titleId}>{name}</h3>
      <label class="switch">
        <input aria-label={m.sources_enabled_aria({ name })} checked={enabled} {disabled} onchange={toggle} role="switch" type="checkbox" />
        <span>{m.sources_enabled()}</span>
      </label>
    </div>
    <SourceStatus {backoffUntil} {enabled} hasIssue={issue !== undefined} {prerequisite} {quotaUntil} />
    {@render details?.()}
    <div class="actions">
      <Button aria-label={m.sources_test_aria({ name })} {disabled} onclick={test} size="sm">
        {pending === 'test' ? m.sources_testing() : m.sources_test()}
      </Button>
      {#if onadvanced}
        <Button aria-label={m.sources_advanced_aria({ name })} disabled={pending !== undefined} onclick={onadvanced} size="sm" variant="ghost"
          >{m.sources_advanced()}</Button
        >
      {/if}
    </div>
    {#if result}<p class:error={result.failed} class="result" role="status">{result.text}</p>{/if}
    {#if issue}<IssueDisplay {here} {issue} />{/if}
  </div>
  <dl class="facts" style:--fact-count={facts.length}>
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

  h3 {
    font: var(--t-title3);
    letter-spacing: var(--t-title3-track);
    overflow-wrap: anywhere;
  }

  .heading,
  .actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-1) var(--s-2);
  }

  .heading {
    justify-content: space-between;
  }

  .result,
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
    grid-template: auto auto / repeat(var(--fact-count), minmax(0, 1fr));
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
