<script lang="ts">
  import { goto } from '$app/navigation'
  import { page } from '$app/state'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Add from '@/components/ui/data-display/icons/add.svelte'
  import Monitor from '@/components/ui/data-display/icons/monitor.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { ConnectionStatus } from '@/gen/armadarr/v1/download_clients_pb'
  import type { DownloadClient, DownloadClientService, DownloadQueueService } from '@/gen/armadarr/v1/download_clients_pb'
  import type { IssueService } from '@/gen/armadarr/v1/issues_pb'
  import { WatchQueue } from '@/lib/client/watch-queue.svelte'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import ClientDialog from './client-dialog.svelte'
  import type { ClientRowState } from './client-row.svelte'
  import ClientRow from './client-row.svelte'
  import { observePollerIssues } from './poller-issues.svelte'

  interface Props {
    clients: Client<typeof DownloadClientService>
    issues: Client<typeof IssueService>
    queue: Client<typeof DownloadQueueService>
  }

  const { clients, issues, queue }: Props = $props()

  const watched = $derived(new WatchQueue(queue))
  const reported = observePollerIssues(
    () => issues,
    () => watched
  )

  let listed = $state.raw<readonly DownloadClient[]>()
  let listFailure = $state<string>()
  let defaultFailure = $state<string>()
  let switching = $state(false)
  const destination = $derived(listed?.find((client) => client.isDefault))
  const categories = $derived(destination?.settings.case === 'qbittorrent' ? destination.settings.value : undefined)
  const movieCategory = $derived((categories?.movieCategory ?? 'movies') || m.download_clients_category_none())
  const seriesCategory = $derived((categories?.seriesCategory ?? 'tv') || m.download_clients_category_none())
  let editing = $state.raw<DownloadClient>()
  let dialogOpen = $state(false)

  const load = async () => {
    try {
      const response = await clients.listClients({})
      listed = response.clients
      listFailure = undefined
    } catch (error) {
      listFailure = connectMessage(error)
    }
  }

  const makeDefault = async (clientId: number) => {
    switching = true
    defaultFailure = undefined
    try {
      await clients.setDefaultClient({ clientId })
      await load()
    } catch (error) {
      defaultFailure = connectMessage(error)
    } finally {
      switching = false
    }
  }

  $effect(() => {
    void load()
  })

  $effect(() => {
    const controller = new AbortController()
    void watched.watch(controller.signal)
    return () => controller.abort()
  })

  const openDialog = (client?: DownloadClient) => {
    editing = client
    dialogOpen = true
  }

  let handledEdit: typeof page.url | undefined = undefined
  $effect(() => {
    const { url } = page
    const edit = url.searchParams.get('edit')
    if (edit === null || listed === undefined || handledEdit === url) {
      return
    }
    handledEdit = url
    const id = Number(edit)
    if (Number.isInteger(id) && id > 0) {
      const client = listed.find((candidate) => candidate.id === id)
      if (client !== undefined) {
        openDialog(client)
      }
    }
    const clean = new URL(url.href)
    clean.searchParams.delete('edit')
    // Shallow routing would leave the edit parameter in Back history.
    void goto(clean, { replace: true, reset: false, state: page.state })
  })

  const stateOf = (client: DownloadClient): ClientRowState => {
    if (!client.enabled) {
      return { label: m.download_clients_disabled(), tone: 'idle' }
    }
    // A client the stream has not reported yet is still being connected, as one that was just saved.
    const state = watched.queues.get(client.id)?.state
    switch (state?.status) {
      case ConnectionStatus.CONNECTED: {
        return { label: m.download_clients_connected(), tone: 'ok' }
      }
      case ConnectionStatus.UNREACHABLE: {
        return { label: m.download_clients_unreachable(), tone: 'wait' }
      }
      default: {
        return { label: m.download_clients_connecting(), tone: 'check' }
      }
    }
  }
</script>

<Panel title={m.download_clients_title()}>
  {#snippet actions()}
    {#if listed === undefined || listed.length > 0}
      <Button onclick={() => openDialog()} size="sm"><Add size="sm" />{m.download_clients_add_client()}</Button>
    {/if}
  {/snippet}
  {#if listFailure !== undefined}
    <div class="failure">
      <Banner>
        <p><b>{m.download_clients_list_failed()}</b></p>
        <p>{listFailure}</p>
      </Banner>
      <span class="retry"><Button onclick={load}>{m.download_clients_try_again()}</Button></span>
    </div>
  {:else if listed === undefined}
    <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else if listed.length === 0}
    <EmptyState title={m.downloads_no_client()}>
      {#snippet icon()}<Monitor />{/snippet}
      {#snippet action()}<Button onclick={() => openDialog()} variant="primary"><Add size="sm" />{m.download_clients_add_client()}</Button>{/snippet}
    </EmptyState>
  {:else}
    <div class="destination">
      <p aria-live="polite">
        {#if destination}
          {m.download_clients_destination({ movies: movieCategory, name: destination.name, series: seriesCategory })}
        {:else}
          {m.download_clients_destination_none()}
        {/if}
      </p>
      {#if defaultFailure !== undefined}<p class="default-failure" role="alert">{defaultFailure}</p>{/if}
    </div>
    <ul class="list">
      {#each listed as client (client.id)}
        <ClientRow
          {client}
          issue={reported().get(client.id)}
          ondefault={() => makeDefault(client.id)}
          onedit={() => openDialog(client)}
          state={stateOf(client)}
          {switching}
        />
      {/each}
    </ul>
  {/if}
</Panel>

<ClientDialog client={editing} {clients} onchange={load} bind:open={dialogOpen} />

<style>
  .list {
    container-type: inline-size;
  }

  .destination {
    padding: var(--s-3) var(--s-5);
    border-bottom: 1px solid var(--line);
    color: var(--text-muted);
    overflow-wrap: anywhere;
  }

  .default-failure {
    color: var(--fail);
  }

  .failure,
  .loading {
    display: grid;
    gap: var(--s-3);
    padding: var(--s-5);
  }

  .retry {
    justify-self: start;
  }
</style>
