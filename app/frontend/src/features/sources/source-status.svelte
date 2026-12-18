<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'
  import type { Timestamp } from '@bufbuild/protobuf/wkt'

  import Status from '@/components/ui/data-display/status/status.svelte'
  import { dateTimeFormat } from '@/lib/i18n/format'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    backoffUntil?: Timestamp
    enabled: boolean
    hasIssue: boolean
    prerequisite?: string
    quotaUntil?: Timestamp
  }

  const { backoffUntil, enabled, hasIssue, prerequisite, quotaUntil }: Props = $props()
  const backoff = $derived(backoffUntil && timestampDate(backoffUntil))
  const quota = $derived(quotaUntil && timestampDate(quotaUntil))
  let now = $state(Date.now())
  const inBackoff = $derived(backoff !== undefined && backoff.getTime() > now)
  const inQuota = $derived(quota !== undefined && quota.getTime() > now)

  $effect(() => {
    const deadlines = enabled ? [backoff?.getTime() ?? 0, quota?.getTime() ?? 0] : []
    let timer: ReturnType<typeof setTimeout> | undefined = undefined
    const tick = () => {
      const current = Date.now()
      now = current
      const next = Math.min(...deadlines.filter((deadline) => deadline > current))
      if (Number.isFinite(next)) {
        timer = setTimeout(tick, Math.min(next - current, 2_147_483_647))
      }
    }
    tick()
    return () => clearTimeout(timer)
  })
</script>

{#snippet deadline(label: string, until: Date)}
  <span class="deadline">
    <Status {label} tone="wait" />
    <span class="hint">{m.sources_until()} <time datetime={until.toISOString()}>{dateTimeFormat({ timeStyle: 'medium' }).format(until)}</time></span>
  </span>
{/snippet}

<div class="state">
  {#if prerequisite}
    <Status label={prerequisite} tone="wait" />
  {:else if !enabled}
    <Status label={m.sources_disabled()} tone="idle" />
  {:else if inBackoff || inQuota}
    {#if inBackoff && backoff}{@render deadline(m.sources_in_backoff(), backoff)}{/if}
    {#if inQuota && quota}{@render deadline(m.sources_quota_reached(), quota)}{/if}
  {:else if hasIssue}
    <Status label={m.sources_needs_attention()} tone="fail" />
  {:else}
    <Status label={m.sources_enabled()} tone="idle" />
  {/if}
</div>

<style>
  .state,
  .deadline {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-1) var(--s-2);
  }

  .hint {
    color: var(--text-muted);
    font: var(--t-footnote);
  }
</style>
