<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Add from '@/components/ui/data-display/icons/add.svelte'
  import Captions from '@/components/ui/data-display/icons/captions.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import LoadFailure from '@/components/ui/feedback/load-failure/load-failure.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { SubtitleProvider, SubtitleProvidersService } from '@/gen/armadarr/v1/subtitle_providers_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import ProviderDialog from './provider-dialog.svelte'
  import ProviderRow from './provider-row.svelte'

  const { client }: { client: Client<typeof SubtitleProvidersService> } = $props()

  let accounts = $state.raw<SubtitleProvider[]>()
  let loadError = $state<unknown>()
  let loading = $state(false)
  let busy = $state(false)
  let open = $state(false)
  let editing = $state.raw<SubtitleProvider>()
  const nextPriority = $derived(Math.min(50, (accounts ?? []).reduce((max, account) => Math.max(max, account.priority), 0) + 1))

  const load = async (signal?: AbortSignal) => {
    loading = true
    try {
      const response = await client.listSubtitleProviders({}, { signal })
      accounts = response.providers.toSorted((left, right) => left.priority - right.priority || left.id - right.id)
      loadError = undefined
    } catch (error) {
      if (!signal?.aborted) {
        loadError = error
      }
    } finally {
      loading = false
    }
  }

  $effect(() => {
    const controller = new AbortController()
    void load(controller.signal)
    return () => controller.abort()
  })

  const openDialog = (account?: SubtitleProvider) => {
    editing = account
    open = true
  }

  const change = async (run: () => Promise<void>) => {
    busy = true
    try {
      await run()
      await load()
    } finally {
      busy = false
    }
  }

  const failureLabels = new Map([
    ['blocked', m.subtitle_providers_failure_blocked],
    ['invalid_response', m.indexers_failure_invalid_response],
    ['quota_exceeded', m.subtitle_providers_failure_quota],
    ['rate_limited', m.indexers_failure_rate_limited],
    ['unauthorized', m.indexers_failure_unauthorized],
    ['unreachable', m.indexers_failure_unreachable],
  ])

  const describeFailure = (account: SubtitleProvider, attempted: boolean, failure: string) => {
    if (!attempted && account.kind === 'opensubtitlescom' && !account.hasCredentials) {
      return m.subtitle_providers_credentials_missing()
    }
    if (failure === '') {
      return m.subtitle_providers_test_skipped()
    }
    return failureLabels.get(failure)?.() ?? m.subtitle_providers_test_unknown()
  }

  const test = async (account: SubtitleProvider) => {
    const { id, name } = account
    try {
      await change(async () => {
        const { attempted, failure } = await client.testSubtitleProvider({ id })
        if (failure !== '' || !attempted) {
          showToast(m.subtitle_providers_test_failed({ name, reason: describeFailure(account, attempted, failure) }), 'error')
        } else {
          showToast(m.subtitle_providers_test_succeeded({ name }))
        }
      })
    } catch (error) {
      showToast(m.subtitle_providers_test_failed({ name, reason: connectMessage(error) }), 'error')
    }
  }

  const toggle = async ({ enabled, id, name }: SubtitleProvider) => {
    try {
      await change(async () => {
        await client.updateSubtitleProvider({ enabled: !enabled, id })
        showToast(enabled ? m.subtitle_providers_now_disabled({ name }) : m.subtitle_providers_now_enabled({ name }))
      })
    } catch (error) {
      showToast(connectMessage(error), 'error')
    }
  }
</script>

<Panel description={m.subtitle_providers_description()} title={m.subtitle_providers_title()}>
  {#snippet actions()}
    {#if accounts?.length}
      <Button disabled={busy || loading} onclick={() => openDialog()} size="sm"><Add size="sm" />{m.subtitle_providers_add()}</Button>
    {/if}
  {/snippet}
  {#if loadError !== undefined}
    <div class="inset">
      <LoadFailure detail={connectMessage(loadError)} disabled={loading} onretry={() => load()} title={m.subtitle_providers_load_failed()} />
    </div>
  {/if}
  {#if accounts === undefined}
    {#if loadError === undefined}<div aria-busy="true" class="inset"><Skeleton width="40%" /><Skeleton width="70%" /></div>{/if}
  {:else if accounts.length === 0}
    <EmptyState title={m.subtitle_providers_empty()}>
      {#snippet icon()}<Captions />{/snippet}
      {#snippet action()}
        <Button disabled={busy || loading} onclick={() => openDialog()} variant="primary"><Add size="sm" />{m.subtitle_providers_add()}</Button>
      {/snippet}
      {m.subtitle_providers_empty_description()}
    </EmptyState>
  {:else}
    <ul class="list" role="list">
      {#each accounts as account (account.id)}
        <ProviderRow
          {account}
          disabled={busy || loading}
          onedit={() => openDialog(account)}
          ontest={() => test(account)}
          ontoggle={() => toggle(account)}
        />
      {/each}
    </ul>
  {/if}
</Panel>

{#if open}
  <ProviderDialog account={editing} {client} {nextPriority} onchange={change} bind:open />
{/if}

<style>
  .inset {
    display: grid;
    gap: var(--s-3);
    padding: var(--s-5);
  }

  .list {
    container-type: inline-size;
  }
</style>
