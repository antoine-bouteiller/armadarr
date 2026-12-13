<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import { untrack } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Add from '@/components/ui/data-display/icons/add.svelte'
  import Download from '@/components/ui/data-display/icons/download.svelte'
  import Monitor from '@/components/ui/data-display/icons/monitor.svelte'
  import Pause from '@/components/ui/data-display/icons/pause.svelte'
  import Play from '@/components/ui/data-display/icons/play.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import PageTitle from '@/components/ui/layout/page-title/page-title.svelte'
  import ActionBar from '@/components/ui/overlays/action-bar/action-bar.svelte'
  import IssueDisplay from '@/features/issues/issue-display.svelte'
  import type { DownloadActivityService } from '@/gen/armadarr/v1/download_activity_pb'
  import { ConnectionStatus } from '@/gen/armadarr/v1/download_clients_pb'
  import type { DownloadClient, DownloadClientService, DownloadQueueService } from '@/gen/armadarr/v1/download_clients_pb'
  import type { Issue, IssueService } from '@/gen/armadarr/v1/issues_pb'
  import type { LibraryService } from '@/gen/armadarr/v1/library_pb'
  import { libraryClient } from '@/lib/client/api'
  import { downloadActivityClient } from '@/lib/client/downloads-api'
  import { WatchQueue } from '@/lib/client/watch-queue.svelte'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import AddDialog from './add-dialog.svelte'
  import DeleteDialog from './delete-dialog.svelte'
  import DownloadTable, { rowKey } from './download-table.svelte'
  import type { DownloadRow } from './download-table.svelte'
  import ImportDialog from './import-dialog.svelte'
  import { connectionStatus } from './status'

  interface Props {
    activity?: Client<typeof DownloadActivityService>
    downloadClient: Client<typeof DownloadClientService>
    downloadQueue: Client<typeof DownloadQueueService>
    issues: Client<typeof IssueService>
    library?: Client<typeof LibraryService>
    target?: string
  }

  const { activity = downloadActivityClient, downloadClient, downloadQueue, issues, library = libraryClient, target: focusScope }: Props = $props()

  const settingsHref = '/settings/download-clients'

  const queue = $derived(new WatchQueue(downloadQueue))
  let reported = $state.raw<Issue[]>([])
  let issueRevision = $state(0)
  let staleDecision = $state(false)
  let importing = $state.raw<{ assign: boolean; issue: Issue; row: DownloadRow }>()
  let clients = $state.raw<DownloadClient[]>()
  let clientsError = $state<string>()
  let selected = $state<string[]>([])
  let adding = $state(false)
  /** The rows a delete confirmation was opened on, and the session each of their clients showed at that time. */
  interface Confirmation {
    /** Why it can no longer be confirmed. Once set, it stays: the operator selects again. */
    invalid?: string
    sessions: ReadonlyMap<number, string>
    targets: DownloadRow[]
  }
  let deleting = $state.raw<Confirmation>()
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
        clientsError = connectMessage(error)
      }
    }
  }

  // The list does not wait for the stream, so the no-client state shows even while the stream is down.
  $effect(() => {
    void loadClients()
  })

  // The list is read again when the queue starts over, or when a client is added, removed or starts a new session.
  // Item events leave this key as it is, so they cause no request.
  const queueKey = $derived(
    [...queue.queues]
      .map(([id, { state }]) => `${id}:${state.sessionId}`)
      .toSorted()
      .join(',')
  )
  let seen = { key: '', snapshots: 0 }
  $effect(() => {
    const current = { key: queueKey, snapshots: queue.snapshots }
    const previous = seen
    seen = current
    if (current.snapshots === 0) {
      return
    }
    if (previous.snapshots === 0) {
      // The read made on mount covers the first snapshot, unless it failed or does not know a client the queue names.
      const outdated = untrack(
        () =>
          clientsError !== undefined || (clients !== undefined && [...queue.queues.keys()].some((id) => !clients?.some((known) => known.id === id)))
      )
      if (outdated) {
        void loadClients()
      }
    } else if (current.snapshots !== previous.snapshots || current.key !== previous.key) {
      void loadClients()
    }
  })

  const connections = $derived(JSON.stringify([...queue.queues].map(([id, { state }]) => [id, state.status, state.sessionId, state.error])))
  $effect(() => {
    // Re-read on connection changes and operator decisions.
    void connections
    void issueRevision
    const controller = new AbortController()
    const { signal } = controller
    let loadingIssues = false
    const load = async () => {
      if (loadingIssues) {
        return
      }
      loadingIssues = true
      try {
        const response = await issues.listIssues({ includeDismissed: true }, { signal })
        if (!signal.aborted) {
          reported = response.issues
        }
      } catch {
        // Keep the last known issues until the next successful read.
      } finally {
        loadingIssues = false
      }
    }
    void load()
    // File issues can change without a queue event, including when every matched episode is imported.
    const timer = setInterval(() => void load(), 5000)
    return () => {
      clearInterval(timer)
      controller.abort()
    }
  })

  const enabledClients = $derived(clients?.filter((client) => client.enabled))
  const clientIssues = $derived(
    reported.filter((issue) => issue.source === 'downloads.poller' && enabledClients?.some((client) => client.id === Number(issue.scope)))
  )
  const issuesByItem = $derived(
    Map.groupBy(
      reported.filter((issue) => issue.source === 'downloads.import'),
      (issue) => issue.scope
    )
  )
  const importLabels = { assign: () => m.downloads_assign(), remove: () => m.common_remove(), retry: () => m.common_retry() }
  const importAction = (reason: string) => {
    switch (reason) {
      case 'unmatched_file':
      case 'ambiguous': {
        return 'assign'
      }
      case 'transcode_failed':
      case 'import_file_failed':
      case 'import_failed': {
        return 'retry'
      }
      case 'multi_episode_file':
      case 'not_an_upgrade': {
        return 'remove'
      }
      default: {
        return undefined
      }
    }
  }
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
      label:
        queue.queues.get(client.id)?.state.status === ConnectionStatus.UNREACHABLE
          ? m.downloads_unreachable_option({ name: client.name })
          : client.name,
      value: client.id,
    }))
  )

  /** Sends one request per client for the named rows, and resolves to the failure message, if any. */
  const send = async (targets: DownloadRow[], call: (clientId: number, itemIds: string[]) => Promise<unknown>) => {
    const byClient = new Map<number, string[]>()
    for (const { clientId, item } of targets) {
      byClient.set(clientId, [...(byClient.get(clientId) ?? []), item.id])
    }
    const results = await Promise.allSettled([...byClient].map(([clientId, itemIds]) => call(clientId, itemIds)))
    const failures = results.flatMap((result) => (result.status === 'rejected' ? [connectMessage(result.reason)] : []))
    return failures.length === 0 ? undefined : [...new Set(failures)].join(' ')
  }

  const act = async (toast: (count: number) => string, call: (clientId: number, itemIds: string[]) => Promise<unknown>) => {
    const targets = selectedRows
    busy = true
    const failure = await send(targets, call)
    busy = false
    if (failure === undefined) {
      showToast(toast(targets.length))
      selected = []
    } else {
      showToast(failure, 'error')
    }
  }

  const sessionOf = (clientId: number) => queue.queues.get(clientId)?.state.sessionId ?? ''

  /** Why the confirmation no longer matches what the page shows, if it does not. */
  const invalidReason = (confirmation: Confirmation) => {
    for (const target of confirmation.targets) {
      const { clientId, clientName, item } = target
      const state = queue.queues.get(clientId)?.state
      const row = rows.find((candidate) => rowKey(candidate) === rowKey(target))
      let problem: string | undefined = undefined
      if (state === undefined || row === undefined) {
        problem = m.downloads_invalid_gone({ name: item.name })
      } else if (state.status === ConnectionStatus.UNREACHABLE) {
        problem = m.downloads_invalid_unreachable({ client: clientName })
      } else if (state.status !== ConnectionStatus.CONNECTED) {
        problem = m.downloads_invalid_connecting({ client: clientName })
      } else if (state.sessionId === '' || state.sessionId !== confirmation.sessions.get(clientId)) {
        problem = m.downloads_invalid_restarted({ client: clientName })
      }
      if (problem !== undefined) {
        return problem
      }
    }
    return undefined
  }

  const openDelete = (targets: DownloadRow[]) => {
    deleting = { sessions: new Map(targets.map(({ clientId }) => [clientId, sessionOf(clientId)])), targets }
  }

  // The confirmation is no longer valid as soon as the page sees its torrents or their sessions change.
  $effect(() => {
    const confirmation = deleting
    if (confirmation !== undefined && confirmation.invalid === undefined) {
      const invalid = invalidReason(confirmation)
      if (invalid !== undefined) {
        deleting = { ...confirmation, invalid }
      }
    }
  })

  const confirmDelete = async (confirmation: Confirmation) => {
    // Every target is checked before any request, so a stale confirmation deletes nothing.
    const invalid = confirmation.invalid ?? invalidReason(confirmation)
    if (invalid !== undefined) {
      deleting = { ...confirmation, invalid }
      return invalid
    }
    const failure = await send(confirmation.targets, (clientId, itemIds) =>
      downloadQueue.deleteDownloads({ clientId, deleteFiles: true, itemIds, sessionId: confirmation.sessions.get(clientId) })
    )
    if (failure === undefined) {
      showToast(m.downloads_deleted_toast({ count: confirmation.targets.length }))
      selected = []
      deleting = undefined
    }
    return failure
  }
</script>

<svelte:head><title>{m.downloads_page_title()}</title></svelte:head>

<div class="page">
  <header class="head">
    <PageTitle>{m.downloads_title()}</PageTitle>
    <Button disabled={addOptions.length === 0} onclick={() => (adding = true)} variant="primary"><Add size="sm" />{m.downloads_add_torrent()}</Button>
  </header>

  {#if enabledClients && enabledClients.length > 0}
    <ul aria-label={m.download_clients_title()} class="clients">
      {#each enabledClients as client (client.id)}
        {@const connection = connectionStatus(queue.queues.get(client.id)?.state.status ?? ConnectionStatus.CONNECTING)}
        <li class="chip">
          <Monitor size="sm" />
          <b>{client.name}</b>
          <Status label={connection.label} tone={connection.tone} />
        </li>
      {/each}
    </ul>
  {/if}

  {#if clientsError}
    <Banner><p><b>{m.downloads_clients_load_failed()}</b> {clientsError}</p></Banner>
  {/if}
  {#if staleDecision}
    <Banner><p>{m.downloads_import_changed()}</p></Banner>
  {/if}
  {#each clientIssues as issue (issue.id)}
    <Banner>
      <IssueDisplay {issue} detail={m.downloads_client_unreachable_detail()} here="/downloads" />
    </Banner>
  {/each}

  {#if enabledClients?.length === 0}
    <div class="no-client">
      <EmptyState title={clients?.length === 0 ? m.downloads_no_client() : m.downloads_no_enabled_client()}>
        {#snippet icon()}<Monitor />{/snippet}
        {#snippet action()}<Button href={settingsHref} variant="primary">{m.downloads_open_settings()}</Button>{/snippet}
      </EmptyState>
    </div>
  {:else}
    <DownloadTable {library} {loading} {rows} bind:selected showClient={(clients?.length ?? 0) > 1} target={focusScope}>
      {#snippet importIssues(row)}
        {#each issuesByItem.get(rowKey(row)) ?? [] as issue (issue.id)}
          {@const action = importAction(issue.reason)}
          <div class="import-issue">
            <div class="import-issue-head">
              <span>{issue.subject}</span>
              {#if action !== undefined}
                <Button
                  disabled={row.stale || busy || (action === 'assign' && !row.item.link?.coverage?.media.case)}
                  onclick={(event) => {
                    event.stopPropagation()
                    staleDecision = false
                    if (action === 'remove') {
                      openDelete([row])
                    } else {
                      importing = { assign: action === 'assign', issue, row }
                    }
                  }}
                  size="sm">{importLabels[action]()}</Button
                >
              {/if}
            </div>
            <IssueDisplay here="/downloads" {issue} />
          </div>
        {/each}
      {/snippet}
      {#snippet empty()}
        <EmptyState title={m.downloads_empty()}>
          {#snippet icon()}<Download />{/snippet}
        </EmptyState>
      {/snippet}
    </DownloadTable>
  {/if}
</div>

<ActionBar
  aria-label={m.downloads_selected_downloads()}
  label={m.downloads_selected_count({ count: selectedRows.length })}
  onDismiss={() => (selected = [])}
  visible={selectedRows.length > 0}
>
  <Button
    disabled={busy}
    onclick={() =>
      act(
        (count) => m.downloads_paused_toast({ count }),
        (clientId, itemIds) => downloadQueue.pauseDownloads({ clientId, itemIds })
      )}
    size="sm"
  >
    <Pause size="sm" />{m.downloads_pause()}
  </Button>
  <Button
    disabled={busy}
    onclick={() =>
      act(
        (count) => m.downloads_resumed_toast({ count }),
        (clientId, itemIds) => downloadQueue.resumeDownloads({ clientId, itemIds })
      )}
    size="sm"
  >
    <Play size="sm" />{m.downloads_resume()}
  </Button>
  <Button disabled={busy} onclick={() => openDelete(selectedRows)} size="sm"><Trash size="sm" />{m.common_delete()}</Button>
</ActionBar>

{#if adding}
  <AddDialog clients={addOptions} {downloadQueue} onclose={() => (adding = false)} />
{/if}
{#if deleting}
  {@const confirmation = deleting}
  <DeleteDialog
    count={confirmation.targets.length}
    invalid={confirmation.invalid}
    onclose={() => (deleting = undefined)}
    onconfirm={() => confirmDelete(confirmation)}
  />
{/if}
{#if importing}
  <ImportDialog
    {activity}
    {library}
    decision={importing}
    onclose={() => (importing = undefined)}
    oncomplete={(stale, issueId) => {
      staleDecision = stale
      if (stale) {
        reported = reported.filter((issue) => issue.id !== issueId)
      }
      issueRevision += 1
    }}
  />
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

  .import-issue {
    display: grid;
    gap: var(--s-1);
    margin-block: var(--s-2);
    white-space: normal;
  }

  .import-issue-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s-2);
    color: var(--text-muted);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  .no-client {
    border: 1px solid var(--line);
    border-radius: var(--r-panel);
    background: var(--surface-1);
  }
</style>
