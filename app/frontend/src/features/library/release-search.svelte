<script lang="ts">
  import type { MessageInitShape } from '@bufbuild/protobuf'
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'
  import { onMount, tick } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'
  import Clock from '@/components/ui/data-display/icons/clock.svelte'
  import Close from '@/components/ui/data-display/icons/close.svelte'
  import Download from '@/components/ui/data-display/icons/download.svelte'
  import Search from '@/components/ui/data-display/icons/search.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import { failureLabel } from '@/features/indexers/failure-label'
  import type { GrabOffer, GrabRequestSchema, GrabbingService, SearchIndexer, SearchRequestSchema } from '@/gen/armadarr/v1/grabbing_pb'
  import { IndexerFailure } from '@/gen/armadarr/v1/indexers_pb'
  import type { SeriesSeason } from '@/gen/armadarr/v1/library_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import { episodeCode, formatBytes } from './format'
  import { reasonLabel } from './reason-label'
  import { groupReleases } from './release-groups'
  import ScoreTooltip from './score-tooltip.svelte'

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
  let indexers = $state.raw<readonly SearchIndexer[]>([])
  let searched = $state.raw<ReadonlyMap<number, IndexerFailure>>(new Map())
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
  const failedIndexers = $derived(
    indexers.filter((indexer) => (searched.get(indexer.id) ?? IndexerFailure.UNSPECIFIED) !== IndexerFailure.UNSPECIFIED)
  )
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
    indexers = []
    searched = new Map()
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
      for await (const { event } of client.search({ target }, { signal: controller.signal })) {
        if (event.case === 'started') {
          const { indexers: listed } = event.value
          indexers = listed
        } else if (event.case === 'indexerSearched') {
          const { failure: outcome, indexerId } = event.value
          searched = new Map(searched).set(indexerId, outcome)
        } else if (event.case === 'results') {
          const { offers: rows, truncated: limited } = event.value
          offers = rows
          truncated = limited
        }
      }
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
      return codes.length === ids.length ? codes.join(', ') : m.library_matched_episode_count({ count: ids.length })
    }
    if (row.matchedMedia.case === 'movieId') {
      return row.matchesTarget ? m.library_searched_movie() : m.library_other_library_movie()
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
        showToast(m.library_grab_confirmed())
        dialog?.close()
      } else if (result.case === 'updatedOffer') {
        const updated = result.value
        offers = offers.map((offer) => (offer.handle === row.handle ? updated : offer))
        if (review?.handle === row.handle) {
          review = updated
        }
        failure =
          hideInvalidQuality && !updated.qualityAllowed && review === undefined
            ? m.library_nothing_added_quality({ option: m.library_hide_invalid_quality() })
            : m.library_nothing_added()
      }
    } catch (error) {
      const { code } = ConnectError.from(error)
      staleCorrection = code === Code.Aborted
      needsSearch = code === Code.NotFound || staleCorrection
      failure = connectMessage(error)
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

{#snippet indexerList(shown: readonly SearchIndexer[])}
  <ul class="indexers">
    {#each shown as indexer (indexer.id)}
      {@const failure = searched.get(indexer.id)}
      <li class={failure === undefined ? 'pending' : failure === IndexerFailure.UNSPECIFIED ? 'answered' : 'failed'}>
        <span>{indexer.name}</span>
        <small>
          {#if failure === undefined}
            <Clock size="sm" />
          {:else if failure === IndexerFailure.UNSPECIFIED}
            <Check size="sm" />
          {:else}
            <Alert size="sm" />
          {/if}
          {failure === undefined
            ? m.library_indexer_searching()
            : failure === IndexerFailure.UNSPECIFIED
              ? m.library_indexer_answered()
              : (failureLabel(failure) ?? m.sources_failure_invalid_response())}
        </small>
      </li>
    {/each}
  </ul>
{/snippet}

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
      <small id={`${id}-kind`}>{m.library_interactive_search()}</small>
      <h2 id={`${id}-heading`}>{label}</h2>
    </div>
    <Button aria-label={m.common_close()} disabled={submitting} onclick={() => dialog?.close()} size="icon" variant="ghost"><Close /></Button>
  </header>
  {#if failure !== undefined}
    <div class="inset"><ErrorText bind:ref={alert} tabindex={-1}>{failure}</ErrorText></div>
  {/if}
  {#if needsSearch}
    <div class="retry"><Button onclick={search} size="sm">{m.library_search_again()}</Button></div>
  {:else if loading}
    <p class="hint inset" role="status">
      {indexers.length === 0 ? m.library_searching_indexers() : m.library_indexers_answered({ done: searched.size, total: indexers.length })}
    </p>
    {#if indexers.length > 0}{@render indexerList(indexers)}{/if}
  {:else if review !== undefined}
    <section class="review">
      <h3 bind:this={reviewHeading} tabindex="-1">
        {target.case === 'season' ? m.library_review_season() : target.case === 'episodeId' ? m.library_review_episode() : m.library_review_movie()}
      </h3>
      <p class="release-name">{review.releaseTitle}</p>
      {#if target.case === 'season'}
        <fieldset disabled={submitting}>
          <legend>{m.library_choose_episodes()}</legend>
          {#each options as episode (episode.id)}
            <label><input bind:group={chosen} type="checkbox" value={episode.id} /> {episode.code} · {episode.title}</label>
          {:else}
            <p class="hint">{m.library_no_confirmable_episodes()}</p>
          {/each}
        </fieldset>
      {:else}
        <p>{m.library_link_download({ label })}</p>
      {/if}
      {@render reasons(review)}
      <footer>
        <Button disabled={submitting} onclick={back} variant="ghost">{m.library_back_to_results()}</Button>
        <Button disabled={submitting || !canConfirm} onclick={confirm} variant="primary">{m.library_confirm_grab()}</Button>
      </footer>
    </section>
  {:else}
    <div class="tools">
      <span class="hint" role="status">{m.library_releases_summary({ count: offers.length - results.hidden, hidden: results.hidden })}</span>
      <label><input bind:checked={hideInvalidQuality} disabled={submitting} type="checkbox" /> {m.library_hide_invalid_quality()}</label>
    </div>
    {#if failedIndexers.length > 0}
      <p class="hint inset">{m.library_indexers_failed()}</p>
      {@render indexerList(failedIndexers)}
    {/if}
    {#if truncated}<p class="hint inset">{m.library_results_truncated()}</p>{/if}
    {#if offers.length === results.hidden}
      <p class="hint inset">
        {results.hidden === 0 ? m.library_no_releases() : m.library_all_quality_disallowed({ option: m.library_hide_invalid_quality() })}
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
                {@const action = !row.matchesTarget ? m.library_review_match() : row.reasons.length > 0 ? m.library_grab_anyway() : m.library_grab()}
                {@const attributed = coverage(row)}
                <li class="result">
                  <div class="score">
                    <ScoreTooltip formats={row.matchedFormats} score={row.score}>
                      <strong>{row.score?.toString() ?? '—'}</strong><small>
                        {row.score === undefined ? m.library_unscored() : m.library_score()}
                      </small>
                    </ScoreTooltip>
                  </div>
                  <div class="info">
                    <b class="release-name">{row.releaseTitle}</b>
                    <p class="meta">
                      <span class="quality">{row.quality || m.library_unknown_quality()}</span>
                      <span>{row.sizeBytes === undefined ? '—' : formatBytes(row.sizeBytes)}</span>
                      <span class="peers">
                        <span
                          aria-label={m.library_seeders({ value: row.seeders?.toString() ?? m.library_unknown_value() })}
                          class="seeders"
                          role="img"
                        >
                          ↑ {row.seeders?.toString() ?? '—'}
                        </span>
                        <span
                          aria-label={m.library_leechers({ value: row.leechers?.toString() ?? m.library_unknown_value() })}
                          class="leechers"
                          role="img"
                        >
                          ↓ {row.leechers?.toString() ?? '—'}
                        </span>
                      </span>
                      <span>{[row.indexerName, ...row.alsoListedBy].join(', ')}</span>
                      {#if attributed !== ''}<span>{attributed}</span>{/if}
                    </p>
                    {@render reasons(row)}
                  </div>
                  <button
                    aria-describedby={row.reasons.length > 0 ? `${id}-${row.handle}-reasons` : undefined}
                    aria-label={m.library_action_release({ action, release: row.releaseTitle })}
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
    flex-wrap: nowrap;
    align-items: flex-start;
    padding: var(--s-4) var(--s-5);
  }
  header > div {
    flex: 1;
    min-width: 0;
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
  .retry {
    padding: var(--s-3) var(--s-5);
  }
  .results,
  .review {
    padding: 0 var(--s-5) var(--s-4);
  }
  .indexers {
    display: grid;
    gap: var(--s-1);
    padding: 0 var(--s-5) var(--s-3);
  }
  .indexers li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s-3);
  }
  .indexers span {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .indexers small {
    display: inline-flex;
    align-items: center;
    gap: var(--s-1);
    white-space: nowrap;
  }
  .answered small {
    color: var(--ok);
  }
  .failed small {
    color: var(--fail);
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
  .score strong,
  .score small {
    display: block;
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
