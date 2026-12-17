<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import Captions from '@/components/ui/data-display/icons/captions.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import type { SubtitleProvider } from '@/gen/armadarr/v1/subtitle_providers_pb'
  import { numberFormat } from '@/lib/i18n/format'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    account: SubtitleProvider
    disabled: boolean
    onedit: () => void
    ontest: () => void
    ontoggle: () => void
  }

  const { account, disabled, onedit, ontest, ontoggle }: Props = $props()
  const windows = [1, 7, 30, 90]
  const kinds = new Map([
    ['gestdown', 'Subvault'],
    ['opensubtitlescom', 'OpenSubtitles.com'],
  ])
  const credentials = $derived.by(() => {
    if (account.kind === 'gestdown') {
      return m.subtitle_providers_credentials_unused()
    }
    return account.hasCredentials ? m.subtitle_providers_credentials_set() : m.subtitle_providers_credentials_missing()
  })
</script>

<li aria-label={account.name} class="row">
  <span class:enabled={account.enabled} class="icon"><Captions size="sm" /></span>
  <div>
    <div class="name">
      <b>{account.name}</b>
      <Tag>{kinds.get(account.kind) ?? account.kind}</Tag>
    </div>
    <p class="detail">{m.subtitle_providers_priority_value({ priority: numberFormat().format(account.priority) })} · {credentials}</p>
  </div>
  <div class="state">
    <Status label={account.enabled ? m.subtitle_providers_enabled() : m.subtitle_providers_disabled()} tone={account.enabled ? 'ok' : 'idle'} />
  </div>
  <div class="actions">
    <Button aria-label={m.subtitle_providers_test_named({ name: account.name })} {disabled} onclick={ontest} size="sm"
      >{m.subtitle_providers_test()}</Button
    >
    <Button
      aria-label={account.enabled
        ? m.subtitle_providers_disable_named({ name: account.name })
        : m.subtitle_providers_enable_named({ name: account.name })}
      {disabled}
      onclick={ontoggle}
      size="sm">{account.enabled ? m.subtitle_providers_disable() : m.subtitle_providers_enable()}</Button
    >
    <Button aria-label={m.subtitle_providers_edit_named({ name: account.name })} {disabled} onclick={onedit} size="sm">{m.common_edit()}</Button>
  </div>
  <dl aria-label={m.subtitle_providers_calls_named({ name: account.name })} class="stats">
    {#each windows as days (days)}
      {@const stat = account.stats.find((value) => value.days === days)}
      <div class="stat">
        <dt>{m.indexers_period_days({ count: days })}</dt>
        <dd>{numberFormat().format(stat?.calls ?? 0n)}</dd>
        {#if stat !== undefined && stat.failures > 0n}
          <dd class="failures">{m.subtitle_providers_failure_count({ count: numberFormat().format(stat.failures) })}</dd>
        {/if}
      </div>
    {/each}
  </dl>
</li>

<style>
  .row {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto auto;
    align-items: center;
    column-gap: var(--s-3);
    row-gap: var(--s-2);
    padding: var(--s-4) var(--s-5);
  }

  .row:not(:first-child) {
    border-top: 1px solid var(--line);
  }

  .icon {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: var(--r-btn);
    background: var(--idle-soft);
    color: var(--idle);
  }

  .icon.enabled {
    background: var(--ok-soft);
    color: var(--ok);
  }

  .name,
  .actions,
  .stats,
  .stat {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2);
  }

  .name {
    overflow-wrap: anywhere;
    font: var(--t-subhead);
  }

  .detail,
  dt,
  .failures {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .stats {
    grid-column: 2 / -1;
    gap: var(--s-1) var(--s-5);
  }

  .stat {
    align-items: baseline;
  }

  dd {
    font: var(--t-subhead);
    font-weight: 600;
  }

  @container (max-width: 560px) {
    .row {
      grid-template-columns: auto minmax(0, 1fr);
    }

    .state,
    .actions {
      grid-column: 2;
    }
  }
</style>
