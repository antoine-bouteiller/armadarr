<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import Film from '@/components/ui/data-display/icons/film.svelte'
  import Tv from '@/components/ui/data-display/icons/tv.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import { posterUrl } from '@/features/library/poster'
  import { titleHref } from '@/features/library/title-id'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import { RequestStatus } from '@/gen/armadarr/v1/requests_pb'
  import { m } from '@/lib/paraglide/messages'

  import { requestKind, requestLine, requestName, requestStatus } from './request-list'
  import type { RequestRow } from './request-list'

  interface Props {
    busy: boolean
    /** Why the last action on the row failed. */
    error?: string
    onapprove: () => void
    ondecline: () => void
    onwithdraw: () => void
    /** The private surface approves and declines. The public one withdraws. */
    admin: boolean
    row: RequestRow
  }

  const { admin, busy, error, onapprove, ondecline, onwithdraw, row }: Props = $props()

  const { request } = $derived(row)
  const status = $derived(requestStatus(request))
  const poster = $derived(posterUrl(request.posterPath))

  let broken = $state(false)
</script>

<div class="request">
  <div class="row">
    <span aria-hidden="true" class="thumb">
      {#if request.kind === LibraryMediaKind.MOVIE}<Film size="sm" />{:else}<Tv size="sm" />{/if}
      {#if poster !== undefined && !broken}<img alt="" loading="lazy" onerror={() => (broken = true)} src={poster} />{/if}
    </span>
    <div class="body">
      <p class="name"><a href={titleHref(request.kind, request.tmdbId)}>{requestName(request)}</a></p>
      <p class="meta">{requestKind(request)}</p>
      <p class="meta">{requestLine(row)}</p>
      <Status label={status.label} tone={status.tone} />
      {#if error !== undefined}<p class="error" role="alert">{error}</p>{/if}
    </div>
    {#if request.status === RequestStatus.PENDING}
      <div class="actions">
        {#if admin}
          <Button disabled={busy} onclick={ondecline} size="sm">{m.requests_decline()}</Button>
          <Button disabled={busy} onclick={onapprove} size="sm" variant="primary">{m.requests_approve()}</Button>
        {:else}
          <Button disabled={busy} onclick={onwithdraw} size="sm">{m.requests_withdraw()}</Button>
        {/if}
      </div>
    {/if}
  </div>
</div>

<style>
  .request {
    container-type: inline-size;
  }

  .row {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s-3) var(--s-4);
  }

  .thumb {
    position: relative;
    display: grid;
    place-items: center;
    width: 32px;
    height: 40px;
    overflow: hidden;
    border-radius: var(--r-sm);
    background: var(--surface-3);
    color: var(--text-muted);
  }

  .thumb img {
    position: absolute;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .body {
    display: grid;
    gap: 2px;
    justify-items: start;
    min-width: 0;
  }

  .name {
    font: var(--t-subhead);
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .name a:hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .meta {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .body :global(.status) {
    margin-top: var(--s-1);
  }

  .error {
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  .actions {
    display: flex;
    gap: var(--s-2);
  }

  @container (max-width: 520px) {
    .row {
      grid-template-columns: 32px minmax(0, 1fr);
    }

    .actions {
      grid-column: 2;
    }
  }
</style>
