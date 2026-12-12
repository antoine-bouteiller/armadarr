<script lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'
  import { SvelteSet } from 'svelte/reactivity'

  import Button from '@/components/ui/actions/button/button.svelte'
  import FilterPills from '@/components/ui/actions/filter-pills/filter-pills.svelte'
  import Inbox from '@/components/ui/data-display/icons/inbox.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import type { LibraryMediaKind, LibrarySettingsService } from '@/gen/armadarr/v1/library_pb'
  import type { ProfileService } from '@/gen/armadarr/v1/profiles_pb'
  import type { RequestAdminService, RequestService, TitlePlacement } from '@/gen/armadarr/v1/requests_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import ApproveDialog from './approve-dialog.svelte'
  import type { Placement } from './approve-dialog.svelte'
  import { adminRows, countPending, inTab, newestFirst, openingTab, ownRows, requestWhat, tabLabel, tabs } from './request-list'
  import type { RequestRow, RequestTab } from './request-list'
  import RequestRowView from './request-row.svelte'

  interface Props {
    admin: Client<typeof RequestAdminService>
    /** Told how many requests wait, each time the list is read. */
    oncount?: (pending: number) => void
    profiles: Client<typeof ProfileService>
    requests: Client<typeof RequestService>
    settings: Client<typeof LibrarySettingsService>
    surface: Surface
  }

  const { admin, oncount, profiles, requests, settings, surface }: Props = $props()

  const isPrivate = $derived(surface === Surface.PRIVATE)

  let listed = $state.raw<readonly RequestRow[]>()
  let failure = $state<string>()
  let tab = $state<RequestTab>()
  let busy = $state(false)
  let loading = $state(false)
  const staleRows = new SvelteSet<number>()
  let rowFailure = $state.raw<{ id: number; message: string }>()
  let approving = $state.raw<{ kind: LibraryMediaKind; placement: TitlePlacement; row: RequestRow }>()

  const listAll = async () => {
    const { requests: everyone } = await admin.listRequests({})
    return everyone
  }

  const listOwn = async () => {
    const { requests: own } = await requests.listMyRequests({})
    return own
  }

  let latest = 0
  // An older read must not undo a newer one on screen.
  const load = async () => {
    loading = true
    latest += 1
    const mine = latest
    try {
      const read = isPrivate ? adminRows(await listAll()) : ownRows(await listOwn())
      if (mine !== latest) {
        return
      }
      listed = newestFirst(read)
      staleRows.clear()
      failure = undefined
      tab ??= openingTab(listed)
      if (isPrivate) {
        oncount?.(countPending(listed))
      }
    } catch (error) {
      if (mine === latest) {
        failure = connectMessage(error)
      }
    } finally {
      if (mine === latest) {
        loading = false
      }
    }
  }

  $effect(() => {
    void load()
  })

  const counts = $derived.by(() => {
    const rows = listed
    return rows === undefined ? undefined : tabs.map((candidate) => ({ count: inTab(rows, candidate).length, value: candidate }))
  })
  const shown = $derived(listed === undefined || tab === undefined ? undefined : inTab(listed, tab))

  const stale = (error: unknown) => {
    const { code } = ConnectError.from(error)
    return code === Code.NotFound || code === Code.FailedPrecondition
  }

  const locked = (row: RequestRow) => busy || loading || staleRows.has(row.request.id)

  const act = async ({ request }: RequestRow, send: () => Promise<unknown>, done: string) => {
    busy = true
    rowFailure = undefined
    try {
      await send()
      staleRows.add(request.id)
      showToast(done)
      await load()
    } catch (error) {
      rowFailure = { id: request.id, message: connectMessage(error) }
      if (stale(error)) {
        staleRows.add(request.id)
        await load()
      }
    } finally {
      busy = false
    }
  }

  const approvedText = (row: RequestRow) =>
    row.request.inLibrary
      ? m.requests_toast_approved_wanted({ what: requestWhat(row.request) })
      : m.requests_toast_approved_added({ what: requestWhat(row.request) })

  const approve = async (row: RequestRow) => {
    const { id, kind, tmdbId } = row.request
    if (row.request.inLibrary) {
      await act(row, () => admin.approveRequest({ id }), approvedText(row))
      return
    }
    busy = true
    rowFailure = undefined
    try {
      const { placement } = await admin.getPlacement({ kind, tmdbId })
      if (placement.case === 'defaults') {
        approving = { kind, placement: placement.value, row }
      } else {
        await act(row, () => admin.approveRequest({ id }), m.requests_toast_approved_wanted({ what: requestWhat(row.request) }))
      }
    } catch (error) {
      rowFailure = { id, message: connectMessage(error) }
    } finally {
      busy = false
    }
  }

  const approveWith = async (current: NonNullable<typeof approving>, { qualityProfileId, rootFolderId }: Placement) => {
    const { row } = current
    const { id } = row.request
    busy = true
    try {
      await admin.approveRequest({ id, qualityProfileId, rootFolderId })
      staleRows.add(id)
      showToast(m.requests_toast_approved_added({ what: requestWhat(row.request) }))
      await load()
      return undefined
    } catch (error) {
      const message = connectMessage(error)
      if (stale(error)) {
        if (approving === current) {
          approving = undefined
        }
        staleRows.add(id)
        rowFailure = { id, message }
        await load()
      } else if (approving !== current) {
        rowFailure = { id, message }
      }
      return message
    } finally {
      busy = false
    }
  }

  const decline = (row: RequestRow) =>
    act(
      row,
      () => admin.declineRequest({ id: row.request.id }),
      m.requests_toast_declined({ requester: row.requester ?? '', what: requestWhat(row.request) })
    )

  const withdraw = (row: RequestRow) =>
    act(row, () => requests.withdrawRequest({ id: row.request.id }), m.requests_toast_withdrawn({ what: requestWhat(row.request) }))
</script>

<svelte:head><title>{m.nav_page_title({ name: m.nav_requests() })}</title></svelte:head>

<div class="page">
  <header class="head">
    <div>
      <h1>{m.nav_requests()}</h1>
      <p class="lede">{isPrivate ? m.requests_lede_private() : m.requests_lede_public()}</p>
    </div>
    {#if counts !== undefined && tab !== undefined}
      <FilterPills
        aria-label={m.library_filter_show()}
        options={counts.map(({ count, value }) => ({ count, label: tabLabel(value), value }))}
        bind:value={tab}
      />
    {/if}
  </header>

  {#if rowFailure !== undefined && !shown?.some((row) => row.request.id === rowFailure?.id)}
    <Banner><p role="alert">{rowFailure.message}</p></Banner>
  {/if}
  {#if failure !== undefined}
    <div class="failure">
      <Banner>
        <p><b>{m.requests_unreadable()}</b></p>
        <p>{failure}</p>
      </Banner>
      <span class="retry"><Button disabled={busy || loading} onclick={load}>{m.requests_try_again()}</Button></span>
    </div>
  {/if}
  {#if shown === undefined && failure === undefined}
    <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else if shown?.length === 0}
    <div class="panel">
      <EmptyState title={tab === 'pending' ? m.requests_empty_pending() : m.requests_empty()}>
        {#snippet icon()}<Inbox />{/snippet}
        {isPrivate ? m.requests_empty_text_private() : m.requests_empty_text_public()}
      </EmptyState>
    </div>
  {:else if shown !== undefined}
    <ul class="panel list">
      {#each shown as row (row.request.id)}
        <li class="item">
          <RequestRowView
            admin={isPrivate}
            busy={locked(row)}
            error={rowFailure?.id === row.request.id ? rowFailure.message : undefined}
            onapprove={() => !locked(row) && approve(row)}
            ondecline={() => !locked(row) && decline(row)}
            onwithdraw={() => !locked(row) && withdraw(row)}
            {row}
          />
        </li>
      {/each}
    </ul>
  {/if}
</div>

{#if approving !== undefined}
  {@const current = approving}
  <ApproveDialog
    kind={current.kind}
    onclose={() => {
      if (approving === current) {
        approving = undefined
      }
    }}
    onsubmit={(placement) => approveWith(current, placement)}
    placement={current.placement}
    {profiles}
    requester={current.row.requester ?? ''}
    {settings}
    what={requestWhat(current.row.request)}
  />
{/if}

<style>
  .page {
    display: grid;
    gap: var(--s-5);
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    justify-content: space-between;
    gap: var(--s-4);
  }

  h1 {
    font: var(--t-title1);
    letter-spacing: var(--t-title1-track);
  }

  .lede {
    margin-top: var(--s-1);
    color: var(--text-muted);
    font: var(--t-subhead);
  }

  .panel {
    border: 1px solid var(--line);
    border-radius: var(--r-panel);
    background: var(--surface-1);
  }

  .item {
    padding: var(--s-4) var(--s-5);
  }

  .item:not(:first-child) {
    border-top: 1px solid var(--line);
  }

  .failure,
  .loading {
    display: grid;
    gap: var(--s-3);
  }

  .retry {
    justify-self: start;
  }

  @media (max-width: 860px) {
    h1 {
      font: var(--t-title2);
      letter-spacing: var(--t-title2-track);
    }
  }
</style>
