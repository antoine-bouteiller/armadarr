<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import { untrack } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import TextLink from '@/components/ui/actions/text-link/text-link.svelte'
  import Add from '@/components/ui/data-display/icons/add.svelte'
  import Download from '@/components/ui/data-display/icons/download.svelte'
  import Pause from '@/components/ui/data-display/icons/pause.svelte'
  import Play from '@/components/ui/data-display/icons/play.svelte'
  import Server from '@/components/ui/data-display/icons/server.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import ActionBar from '@/components/ui/overlays/action-bar/action-bar.svelte'
  import { ConnectionStatus } from '@/gen/armadarr/v1/download_clients_pb'
  import type { DownloadClient, DownloadClientService, DownloadQueueService } from '@/gen/armadarr/v1/download_clients_pb'
  import { WatchQueue } from '@/lib/client/watch-queue.svelte'

  import AddDialog from './add-dialog.svelte'
  import DeleteDialog from './delete-dialog.svelte'
  import DownloadTable, { rowKey } from './download-table.svelte'
  import type { DownloadRow } from './download-table.svelte'
  import { plural } from './format'
  import { errorMessage } from './request'
  import { connectionStatus } from './status'

  interface Props {
    downloadClient: Client<typeof DownloadClientService>
    downloadQueue: Client<typeof DownloadQueueService>
  }

  const { downloadClient, downloadQueue }: Props = $props()

  const settingsHref = '/settings/download-clients'

  const queue = $derived(new WatchQueue(downloadQueue))
  let clients = $state.raw<DownloadClient[]>()
  let clientsError = $state<string>()
  let selected = $state<string[]>([])
  let adding = $state(false)
  let deleting = $state.raw<DownloadRow[]>()
  let busy = $state(false)

  $effect(() => {
    const controller = new AbortController()
    void queue.watch(controller.signal)
    return () => controller.abort()
  })

  // Only the newest answer counts, so a slow earlier one cannot overwrite it.
  let requested = 0
  const loadClients = async () => {
    requested += 1
    const request = requested
    try {
      const { clients: listed } = await downloadClient.listClients({})
      if (request === requested) {
        clients = listed
        clientsError = undefined
      }
    } catch (error) {
      if (request === requested) {
        clientsError = errorMessage(error)
      }
    }
  }

  // The list does not wait for the stream, so the no-client state shows even while the stream is down.
  $effect(() => {
    void loadClients()
  })

  // It is read again after the queue starts over, or names a client the list lacks, or when the last read failed.
  const queuedClients = $derived([...queue.queues.keys()].toSorted().join(','))
  $effect(() => {
    void queue.snapshots
    const ids = queuedClients === '' ? [] : queuedClients.split(',')
    const outdated = untrack(
      () => clientsError !== undefined || (clients !== undefined && ids.some((id) => !clients?.some((known) => known.id === id)))
    )
    if (queue.snapshots > 1 || outdated) {
      void loadClients()
    }
  })

  const enabledClients = $derived(clients?.filter((client) => client.enabled))
  const unreachable = $derived(
    (enabledClients ?? []).flatMap((client) => {
      const state = queue.queues.get(client.id)?.state
      return state?.status === ConnectionStatus.UNREACHABLE ? [{ client, error: state.error }] : []
    })
  )
  const rows = $derived.by(() => {
    const result: DownloadRow[] = []
    for (const client of enabledClients ?? []) {
      const watched = queue.queues.get(client.id)
      const stale = watched?.state.status === ConnectionStatus.UNREACHABLE
      for (const item of watched?.items.values() ?? []) {
        result.push({ clientId: client.id, clientName: client.name, item, stale })
      }
    }
    return result.toSorted(
      (left, right) =>
        Number(right.item.addedAt?.seconds ?? 0n) - Number(left.item.addedAt?.seconds ?? 0n) || left.item.name.localeCompare(right.item.name)
    )
  })
  // A client that became unreachable since the row was selected no longer takes actions.
  const selectedRows = $derived(rows.filter((row) => !row.stale && selected.includes(rowKey(row))))
  const loading = $derived(!queue.loaded || enabledClients === undefined)
  const addOptions = $derived(
    (enabledClients ?? []).map((client) => ({
      label: queue.queues.get(client.id)?.state.status === ConnectionStatus.UNREACHABLE ? `${client.name} (unreachable)` : client.name,
      value: client.id,
    }))
  )

  /** Sends one request per client for the named rows, and resolves to the failure message, if any. */
  const send = async (targets: DownloadRow[], call: (clientId: string, itemIds: string[]) => Promise<unknown>) => {
    const byClient = new Map<string, string[]>()
    for (const { clientId, item } of targets) {
      byClient.set(clientId, [...(byClient.get(clientId) ?? []), item.id])
    }
    const results = await Promise.allSettled([...byClient].map(([clientId, itemIds]) => call(clientId, itemIds)))
    const failures = results.flatMap((result) => (result.status === 'rejected' ? [errorMessage(result.reason)] : []))
    return failures.length === 0 ? undefined : [...new Set(failures)].join(' ')
  }

  const act = async (verb: string, call: (clientId: string, itemIds: string[]) => Promise<unknown>) => {
    const targets = selectedRows
    busy = true
    const failure = await send(targets, call)
    busy = false
    if (failure === undefined) {
      showToast(`${verb} ${plural(targets.length, 'torrent')}`)
      selected = []
    } else {
      showToast(failure, 'error')
    }
  }

  const confirmDelete = async (targets: DownloadRow[], deleteFiles: boolean) => {
    const failure = await send(targets, (clientId, itemIds) => downloadQueue.deleteDownloads({ clientId, deleteFiles, itemIds }))
    if (failure === undefined) {
      showToast(`Deleted ${plural(targets.length, 'torrent')}`)
      selected = []
      deleting = undefined
    }
    return failure
  }
</script>

<svelte:head><title>Downloads · Armadarr</title></svelte:head>

<div class="page">
  <header class="head">
    <h1>Downloads</h1>
    <Button disabled={addOptions.length === 0} onclick={() => (adding = true)} variant="primary"><Add size="sm" />Add torrent</Button>
  </header>

  {#if enabledClients && enabledClients.length > 0}
    <ul aria-label="Download clients" class="clients">
      {#each enabledClients as client (client.id)}
        {@const connection = connectionStatus(queue.queues.get(client.id)?.state.status ?? ConnectionStatus.CONNECTING)}
        <li class="chip">
          <Server size="sm" />
          <b>{client.name}</b>
          <Status label={connection.label} tone={connection.tone} />
        </li>
      {/each}
    </ul>
  {/if}

  {#if clientsError}
    <Banner><p><b>Could not load the download clients:</b> {clientsError}</p></Banner>
  {/if}
  {#each unreachable as { client, error } (client.id)}
    <Banner>
      <p><b>{client.name} is unreachable:</b> {error}</p>
      <p>
        Its last known downloads stay in the list, dimmed, and can't be changed until it's back. <TextLink href={settingsHref}>Edit client</TextLink>
      </p>
    </Banner>
  {/each}

  {#if enabledClients?.length === 0}
    <div class="no-client">
      <EmptyState title={clients?.length === 0 ? 'No download client' : 'No enabled download client'}>
        {#snippet icon()}<Server />{/snippet}
        {clients?.length === 0 ? 'Add qBittorrent in Settings' : 'Enable a client in Settings'} to see and manage its downloads here.
        {#snippet action()}<Button href={settingsHref} variant="primary">Open settings</Button>{/snippet}
      </EmptyState>
    </div>
  {:else}
    <DownloadTable {loading} {rows} bind:selected showClient={(clients?.length ?? 0) > 1}>
      {#snippet empty()}
        <EmptyState title="No downloads">
          {#snippet icon()}<Download />{/snippet}
          Grabs from your library land here. You can also add a torrent by magnet link or file.
        </EmptyState>
      {/snippet}
    </DownloadTable>
  {/if}
</div>

<ActionBar aria-label="Selected downloads" label="{selectedRows.length} selected" onDismiss={() => (selected = [])} visible={selectedRows.length > 0}>
  <Button disabled={busy} onclick={() => act('Paused', (clientId, itemIds) => downloadQueue.pauseDownloads({ clientId, itemIds }))} size="sm">
    <Pause size="sm" />Pause
  </Button>
  <Button disabled={busy} onclick={() => act('Resumed', (clientId, itemIds) => downloadQueue.resumeDownloads({ clientId, itemIds }))} size="sm">
    <Play size="sm" />Resume
  </Button>
  <Button disabled={busy} onclick={() => (deleting = selectedRows)} size="sm"><Trash size="sm" />Delete</Button>
</ActionBar>

{#if adding}
  <AddDialog clients={addOptions} {downloadQueue} onclose={() => (adding = false)} />
{/if}
{#if deleting}
  {@const targets = deleting}
  <DeleteDialog count={targets.length} onclose={() => (deleting = undefined)} onconfirm={(deleteFiles) => confirmDelete(targets, deleteFiles)} />
{/if}

<style>
  .page {
    display: grid;
    gap: var(--s-5);
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s-5);
  }

  h1 {
    font: var(--t-title1);
    letter-spacing: var(--t-title1-track);
  }

  .clients {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s-2);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .chip {
    display: inline-flex;
    align-items: center;
    gap: var(--s-2);
    height: 28px;
    padding: 0 var(--s-3);
    border: 1px solid var(--line);
    border-radius: var(--r-pill);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .chip b {
    color: var(--text);
    font-weight: 600;
  }

  .no-client {
    border: 1px solid var(--line);
    border-radius: var(--r-panel);
    background: var(--surface-1);
  }
</style>
