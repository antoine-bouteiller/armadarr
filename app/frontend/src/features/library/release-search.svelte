<script lang="ts">
  import type { MessageInitShape } from '@bufbuild/protobuf'
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'
  import { onMount, tick } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'
  import Close from '@/components/ui/data-display/icons/close.svelte'
  import Download from '@/components/ui/data-display/icons/download.svelte'
  import Search from '@/components/ui/data-display/icons/search.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import type { GrabOffer, GrabRequestSchema, GrabbingService, SearchRequestSchema } from '@/gen/armadarr/v1/grabbing_pb'
  import type { SeriesSeason } from '@/gen/armadarr/v1/library_pb'

  import { connectMessage } from './connect-message'
  import { episodeCode, formatBytes, plural } from './format'
  import { reasonLabel } from './reason-label'
  import { groupReleases } from './release-groups'

  interface Props {
    client: Client<typeof GrabbingService>
    label: string
    onclose: () => void
    onreloadseasons?: (signal: AbortSignal) => Promise<void>
    seasons?: readonly SeriesSeason[]
    target: NonNullable<MessageInitShape<typeof SearchRequestSchema>['target']>
  }

  const { client, label, onclose, onreloadseasons, seasons = [], target }: Props = $props()

  const id = $props.id()
  const controller = new AbortController()
  let dialog = $state<HTMLDialogElement>()
  let alert: HTMLParagraphElement | undefined = $state()
  let reviewHeading: HTMLHeadingElement | undefined = $state()
  let offers = $state.raw<readonly GrabOffer[]>([])
  let review = $state.raw<GrabOffer>()
  let chosen = $state<number[]>([])
  let hideInvalidQuality = $state(true)
  let loading = $state(true)
  let truncated = $state(false)
  let submitting = $state(false)
  let needsSearch = $state(false)
  let staleCorrection = false
  let failure = $state<string>()
  const results = $derived(groupReleases(offers, hideInvalidQuality))
  const episodes = $derived(
    seasons.flatMap(({ episodes: seasonEpisodes, number: season }) =>
      seasonEpisodes
        .filter((episode) => episode.id > 0)
        .map((episode) => ({ code: episodeCode(season, episode.number), id: episode.id, title: episode.title }))
    )
  )
  const episodeById = $derived(new Map(episodes.map((episode) => [episode.id, episode])))
  const options = $derived.by(() => {
    const suggested = new Set(review?.suggestedEpisodeIds)
    return suggested.size === 0 ? episodes : episodes.toSorted((left, right) => Number(suggested.has(right.id)) - Number(suggested.has(left.id)))
  })
  const canConfirm = $derived(target.case !== 'season' || (chosen.length > 0 && chosen.every((episodeId) => episodeById.has(episodeId))))

  const search = async () => {
    loading = true
    hideInvalidQuality = true
    offers = []
    review = undefined
    chosen = []
    needsSearch = false
    failure = undefined
    try {
      if (staleCorrection && target.case === 'season') {
        await onreloadseasons?.(controller.signal)
        if (controller.signal.aborted) {
          return
        }
      }
      staleCorrection = false
      const { offers: rows, truncated: limited } = await client.search({ target }, { signal: controller.signal })
      offers = rows
      truncated = limited
    } catch (error) {
      if (!controller.signal.aborted) {
        failure = connectMessage(error)
        needsSearch = true
      }
    } finally {
      loading = false
    }
  }

  onMount(() => {
    dialog?.showModal()
    void search()
    return () => controller.abort()
  })

  const describe = (reason: string) => reasonLabel(reason, (episodeId) => episodeById.get(episodeId)?.code)

  const coverage = (row: GrabOffer) => {
    if (row.matchedMedia.case === 'episodes') {
      const ids = row.matchedMedia.value.episodeIds
      const codes = ids.flatMap((episodeId) => episodeById.get(episodeId)?.code ?? [])
      return codes.length === ids.length ? codes.join(', ') : plural(ids.length, 'matched episode')
    }
    if (row.matchedMedia.case === 'movieId') {
      return row.matchesTarget ? 'Searched movie' : 'Another library movie'
    }
    return ''
  }

  const back = async () => {
    const handle = review?.handle
    review = undefined
    failure = undefined
    await tick()
    const button = dialog?.querySelector<HTMLButtonElement>(`button[data-offer="${CSS.escape(handle ?? '')}"]`)
    const focus = button ?? dialog?.querySelector('button')
    focus?.focus()
  }

  const reviewOffer = async (row: GrabOffer) => {
    review = row
    failure = undefined
    chosen =
      row.suggestedEpisodeIds.length > 0 && row.suggestedEpisodeIds.every((episodeId) => episodeById.has(episodeId))
        ? [...row.suggestedEpisodeIds]
        : []
    await tick()
    reviewHeading?.focus()
  }

  const submit = async (row: GrabOffer, correction?: MessageInitShape<typeof GrabRequestSchema>['correction']) => {
    if (submitting || needsSearch) {
      return
    }
    submitting = true
    failure = undefined
    try {
      const { result } = await client.grab({ acknowledgedReasons: row.reasons, correction, handle: row.handle })
      if (result.case === 'downloadId') {
        showToast('Grab confirmed. See Downloads.')
        dialog?.close()
      } else if (result.case === 'updatedOffer') {
        const updated = result.value
        offers = offers.map((offer) => (offer.handle === row.handle ? updated : offer))
        if (review?.handle === row.handle) {
          review = updated
        }
        failure =
          hideInvalidQuality && !updated.qualityAllowed && review === undefined
            ? 'Nothing was added. Turn off “Hide invalid quality” to review the updated reasons.'
            : 'Nothing was added. Review the updated reasons before grabbing again.'
      }
    } catch (error) {
      const { code, rawMessage } = ConnectError.from(error)
      staleCorrection = code === Code.Aborted
      needsSearch = code === Code.NotFound || staleCorrection
      failure = rawMessage
    } finally {
      submitting = false
      if (failure !== undefined) {
        await tick()
        alert?.focus()
      }
    }
  }

  const confirm = () => {
    if (review === undefined || !canConfirm) {
      return
    }
    if (target.case === 'movieId') {
      void submit(review, { case: 'movieId', value: target.value })
    } else if (target.case === 'episodeId') {
      void submit(review, { case: 'episodes', value: { episodeIds: [target.value] } })
    } else if (target.case === 'season') {
      void submit(review, { case: 'episodes', value: { episodeIds: chosen } })
    }
  }
</script>

{#snippet reasons(row: GrabOffer)}
  {#if row.reasons.length > 0}
    <ul class="reasons" id={`${id}-${row.handle}-reasons`}>
      {#each row.reasons as reason (reason)}
        <li>{describe(reason)}</li>
      {/each}
    </ul>
  {/if}
{/snippet}

<dialog
  aria-labelledby={`${id}-kind ${id}-heading`}
  bind:this={dialog}
  oncancel={(event) => {
    if (submitting) {
      event.preventDefault()
    }
  }}
  {onclose}
>
  <header>
    <div>
      <small id={`${id}-kind`}>Interactive search</small>
      <h2 id={`${id}-heading`}>{label}</h2>
    </div>
    <Button aria-label="Close" disabled={submitting} onclick={() => dialog?.close()} size="icon" variant="ghost"><Close /></Button>
  </header>
  {#if failure !== undefined}
    <p bind:this={alert} class="error" role="alert" tabindex="-1">{failure}</p>
  {/if}
  {#if needsSearch}
    <div class="retry"><Button onclick={search} size="sm">Search again</Button></div>
  {:else if loading}
    <p class="hint inset" role="status">Searching available indexers…</p>
  {:else if review !== undefined}
    <section class="review">
      <h3 bind:this={reviewHeading} tabindex="-1">
        {target.case === 'season'
          ? 'Which episodes does this release contain?'
          : target.case === 'episodeId'
            ? 'Use the searched episode?'
            : 'Use the searched movie?'}
      </h3>
      <p class="release-name">{review.releaseTitle}</p>
      {#if target.case === 'season'}
        <fieldset disabled={submitting}>
          <legend>Choose the exact episodes this release contains.</legend>
          {#each options as episode (episode.id)}
            <label><input bind:group={chosen} type="checkbox" value={episode.id} /> {episode.code} · {episode.title}</label>
          {:else}
            <p class="hint">No episodes in this series can be confirmed.</p>
          {/each}
        </fieldset>
      {:else}
        <p>Link this download to {label}.</p>
      {/if}
      {@render reasons(review)}
      <footer>
        <Button disabled={submitting} onclick={back} variant="ghost">Back to results</Button>
        <Button disabled={submitting || !canConfirm} onclick={confirm} variant="primary">Confirm grab</Button>
      </footer>
    </section>
  {:else}
    <div class="tools">
      <span class="hint" role="status">{plural(offers.length - results.hidden, 'release')} shown · {results.hidden} hidden by quality</span>
      <label><input bind:checked={hideInvalidQuality} disabled={submitting} type="checkbox" /> Hide invalid quality</label>
    </div>
    {#if truncated}<p class="hint inset">Some results were omitted because the search returned too many releases.</p>{/if}
    {#if offers.length === results.hidden}
      <p class="hint inset">
        {results.hidden === 0
          ? 'No releases found from available indexers.'
          : 'All results have a disallowed quality. Turn off “Hide invalid quality” to see them.'}
      </p>
    {/if}
    <div class="results">
      {#each results.groups as group (group.key)}
        {#if group.rows.length > 0}
          <section class={group.key} aria-labelledby={`${id}-${group.key}`}>
            <h3 id={`${id}-${group.key}`}>
              {#if group.key === 'ready'}<Check size="sm" />{:else if group.key === 'rejected'}<Alert size="sm" />{:else}<Search size="sm" />{/if}
              {group.label} <small>{group.rows.length}</small>
            </h3>
            <ul>
              {#each group.rows as row (row.handle)}
                {@const action = !row.matchesTarget ? 'Review match' : row.reasons.length > 0 ? 'Grab anyway' : 'Grab'}
                {@const attributed = coverage(row)}
                <li class="result">
                  <div class="score">
                    <strong>{row.score?.toString() ?? '—'}</strong><small>{row.score === undefined ? 'Unscored' : 'Score'}</small>
                  </div>
                  <div class="info">
                    <b class="release-name">{row.releaseTitle}</b>
                    <p class="meta">
                      <span class="quality">{row.quality || 'Unknown quality'}</span>
                      <span>{row.sizeBytes === undefined ? '—' : formatBytes(row.sizeBytes)}</span>
                      <span class="peers">
                        <span aria-label={`Seeders: ${row.seeders?.toString() ?? 'unknown'}`} class="seeders" role="img"
                          >↑ {row.seeders?.toString() ?? '—'}</span
                        >
                        <span aria-label={`Leechers: ${row.leechers?.toString() ?? 'unknown'}`} class="leechers" role="img"
                          >↓ {row.leechers?.toString() ?? '—'}</span
                        >
                      </span>
                      <span>{row.indexerName}</span>
                      {#if attributed !== ''}<span>{attributed}</span>{/if}
                    </p>
                    {@render reasons(row)}
                  </div>
                  <button
                    aria-describedby={row.reasons.length > 0 ? `${id}-${row.handle}-reasons` : undefined}
                    aria-label={`${action}: ${row.releaseTitle}`}
                    class="row-action"
                    data-offer={row.handle}
                    disabled={submitting}
                    onclick={() => (row.matchesTarget ? submit(row) : reviewOffer(row))}
                    title={action}
                    type="button"
                  >
                    {#if row.matchesTarget}<Download size="sm" />{:else}<ChevronRight size="sm" />{/if}
                    <span>{action}</span>
                  </button>
                </li>
              {/each}
            </ul>
          </section>
        {/if}
      {/each}
    </div>
  {/if}
</dialog>

<style>
  dialog {
    width: min(820px, calc(100vw - 32px));
    max-height: 90dvh;
    margin: auto;
    padding: 0;
    border: 0;
    border-radius: var(--r-modal);
    background: var(--surface-1);
    color: var(--text);
    box-shadow: var(--shadow-modal);
  }
  dialog::backdrop {
    background: var(--scrim);
  }
  header,
  .tools,
  footer {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--s-2);
  }
  header {
    padding: var(--s-4) var(--s-5);
  }
  h2 {
    font: var(--t-title3);
    overflow-wrap: anywhere;
  }
  small,
  .hint,
  .meta {
    color: var(--text-muted);
    font: var(--t-footnote);
  }
  .tools {
    padding: var(--s-3) var(--s-5);
    background: var(--surface-2);
  }
  label {
    display: flex;
    align-items: center;
    gap: var(--s-2);
    cursor: pointer;
  }
  .inset,
  .error,
  .retry {
    padding: var(--s-3) var(--s-5);
  }
  .error {
    color: var(--fail);
  }
  .results,
  .review {
    padding: 0 var(--s-5) var(--s-4);
  }
  .review {
    display: grid;
    gap: var(--s-3);
  }
  h3 {
    display: flex;
    align-items: center;
    gap: var(--s-2);
    padding: var(--s-4) 0 var(--s-2);
    font: var(--t-subhead);
    font-weight: 650;
  }
  .ready h3 {
    color: var(--ok);
  }
  .rejected h3 {
    color: var(--wait);
  }
  .wrong h3 {
    color: var(--text-muted);
  }
  .result {
    display: grid;
    grid-template-columns: minmax(58px, auto) minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s-3);
    padding: var(--s-3) 0;
    border-top: 1px solid var(--line);
  }
  .score {
    display: grid;
    justify-items: center;
    padding: var(--s-2) var(--s-1);
    background: var(--surface-2);
    border-radius: var(--r-card);
  }
  .score strong {
    font: var(--t-title3);
    font-variant-numeric: tabular-nums;
  }
  .ready .score {
    background: var(--ok-soft);
  }
  .release-name {
    overflow-wrap: anywhere;
  }
  .meta,
  .peers {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-1) var(--s-2);
  }
  .quality {
    background: var(--surface-2);
    border-radius: var(--r-btn);
    padding: 0 var(--s-2);
  }
  .seeders {
    color: var(--ok);
  }
  .leechers {
    color: var(--fail);
  }
  .reasons {
    padding-left: var(--s-4);
    list-style: disc;
    color: var(--text-muted);
    font: var(--t-footnote);
  }
  .row-action {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: var(--s-2);
    min-height: 30px;
    padding: 0 var(--s-3);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    font: var(--t-footnote);
    white-space: nowrap;
  }
  .row-action:hover:not(:disabled) {
    background: var(--surface-3);
  }
  .row-action:disabled {
    opacity: 0.45;
  }
  fieldset {
    display: grid;
    gap: var(--s-2);
    max-height: 40dvh;
    overflow-y: auto;
    padding: var(--s-3);
    border: 1px solid var(--line);
    border-radius: var(--r-card);
  }
  legend {
    padding-inline: var(--s-1);
    font: var(--t-footnote);
    color: var(--text-muted);
  }
  footer {
    justify-content: flex-end;
  }
  @media (max-width: 640px) {
    dialog {
      width: 100%;
      max-width: none;
      margin: auto 0 0;
      border-radius: var(--r-modal) var(--r-modal) 0 0;
    }
    .result {
      grid-template-columns: 56px minmax(0, 1fr) 44px;
      gap: var(--s-2);
    }
    .score strong {
      font: var(--t-subhead);
      overflow-wrap: anywhere;
      text-align: center;
    }
    .row-action {
      min-height: 44px;
      padding: 0;
    }
    .row-action span {
      display: none;
    }
  }
</style>
