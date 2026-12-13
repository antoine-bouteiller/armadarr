<script lang="ts">
  import type { MessageInitShape } from '@bufbuild/protobuf'
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import Checkbox from '@/components/ui/forms/checkbox/checkbox.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import { episodeCode } from '@/features/downloads/link'
  import type { DownloadActivityService, DownloadCoverageSchema } from '@/gen/armadarr/v1/download_activity_pb'
  import type { LibraryService, MovieSummary, Series, SeriesSummary } from '@/gen/armadarr/v1/library_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import type { DownloadIssue } from './download-activity'
  import { issueMessage } from './issue-message'

  interface Props {
    action: DownloadIssue
    activity: Client<typeof DownloadActivityService>
    library: Client<typeof LibraryService>
    onclose: () => void
    onresolved: () => void
    onstale: () => void
  }

  const { action, activity, library, onclose, onresolved, onstale }: Props = $props()
  const identifying = $derived(action.kind === 'ambiguous_download')
  let open = $state(true)
  let busy = $state(false)
  let failure = $state<string>()
  let catalogFailure = $state<string>()
  let mediaKind = $state('movie')
  let titles = $state.raw<{ movie: MovieSummary[]; series: SeriesSummary[] }>()
  let query = $state('')
  let picked = $state('')
  let detail = $state.raw<Series>()
  let detailError = $state<string>()
  let episodeIds = $state<number[]>([])

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  $effect(() => {
    if (!identifying) {
      return
    }
    const controller = new AbortController()
    const options = { signal: controller.signal }
    void Promise.all([library.listMovies({}, options), library.listSeries({}, options)])
      .then(([movies, series]) => {
        if (!controller.signal.aborted) {
          titles = { movie: movies.movies, series: series.series }
        }
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) {
          catalogFailure = connectMessage(error)
        }
      })
    return () => controller.abort()
  })

  const options = $derived.by(() => {
    const all = mediaKind === 'movie' ? titles?.movie : titles?.series
    const filtered = all?.filter((title) => title.title.toLowerCase().includes(query.trim().toLowerCase())) ?? []
    return [
      { label: m.issues_download_choose_title(), value: '' },
      ...filtered.map((title) => ({ label: title.year > 0 ? `${title.title} (${title.year})` : title.title, value: String(title.id) })),
    ]
  })
  const selected = $derived(options.some((option) => option.value === picked) ? Number(picked) : 0)
  const seriesId = $derived(mediaKind === 'series' ? selected : 0)
  const series = $derived(detail?.summary?.id === seriesId ? detail : undefined)
  const chosenEpisodes = $derived(
    series?.seasons.flatMap((season) => season.episodes.filter((episode) => episodeIds.includes(episode.id)).map((episode) => episode.id)) ?? []
  )

  $effect(() => {
    const id = seriesId
    detail = undefined
    detailError = undefined
    episodeIds = []
    if (id === 0) {
      return
    }
    const controller = new AbortController()
    void library
      .getSeries({ id }, { signal: controller.signal })
      .then((result) => {
        if (!controller.signal.aborted) {
          detail = result.series
        }
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) {
          detailError = connectMessage(error)
        }
      })
    return () => controller.abort()
  })

  const toggle = (id: number) => {
    episodeIds = episodeIds.includes(id) ? episodeIds.filter((episode) => episode !== id) : [...episodeIds, id]
  }

  const coverage = $derived.by((): MessageInitShape<typeof DownloadCoverageSchema> | undefined => {
    if (mediaKind === 'movie' && selected > 0) {
      return { media: { case: 'movieId', value: selected } }
    }
    if (seriesId > 0 && chosenEpisodes.length > 0) {
      return { media: { case: 'series', value: { episodeIds: chosenEpisodes, seriesId } } }
    }
    return undefined
  })

  const send = async (call: () => Promise<unknown>) => {
    busy = true
    failure = undefined
    try {
      await call()
      onresolved()
      open = false
    } catch (error) {
      if (ConnectError.from(error).code === Code.FailedPrecondition) {
        onstale()
        open = false
      } else {
        failure = connectMessage(error)
      }
    } finally {
      busy = false
    }
  }

  const target = $derived({ clientId: action.clientId, issueId: action.issueId, itemId: action.itemId })
  const confirm = () => {
    if (coverage !== undefined) {
      return send(() => activity.confirmCoverage({ ...target, coverage }))
    }
  }
  const resolve = (blocklist: boolean) => send(() => activity.resolveRemoval({ ...target, blocklist }))
</script>

<Dialog bind:open title={identifying ? m.issues_download_confirm_title() : m.issues_download_resolve_title()}>
  <p class="context">{issueMessage(action.issue)}</p>
  <p class="subject">{m.issues_download_item({ itemId: action.itemId })}</p>
  {#if identifying}
    <p>{m.issues_download_choose()}</p>
    {#if catalogFailure}
      <ErrorText>{catalogFailure}</ErrorText>
    {:else if titles === undefined}
      <p aria-busy="true">{m.issues_download_loading_titles()}</p>
    {:else}
      <SelectField
        label={m.issues_download_media_type()}
        options={[
          { value: 'movie', label: m.issues_download_movie() },
          { value: 'series', label: m.issues_download_series() },
        ]}
        bind:value={
          () => mediaKind,
          (value) => {
            mediaKind = value ?? 'movie'
            picked = ''
            query = ''
          }
        }
      />
      <TextField
        label={m.issues_download_filter()}
        bind:value={
          () => query,
          (value) => {
            query = value
            picked = ''
          }
        }
      />
      <SelectField label={m.issues_download_library_title()} {options} bind:value={() => picked, (value) => (picked = value ?? '')} />
      {#if detailError}
        <ErrorText>{detailError}</ErrorText>
      {:else if seriesId !== 0 && series === undefined}
        <p aria-busy="true">{m.issues_download_loading_episodes()}</p>
      {:else if series}
        <fieldset class="episodes">
          <legend>{m.issues_download_exact_episodes()}</legend>
          {#each series.seasons as season (season.number)}
            {#each season.episodes as episode (episode.id)}
              <label>
                <Checkbox bind:checked={() => episodeIds.includes(episode.id), () => toggle(episode.id)} />
                <span>{episodeCode(season.number, episode.number)} {episode.title}</span>
              </label>
            {/each}
          {/each}
        </fieldset>
      {/if}
    {/if}
  {:else}
    <p>{m.issues_download_release_help()}</p>
  {/if}
  {#if failure}<ErrorText>{failure}</ErrorText>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    {#if identifying}
      <Button disabled={busy || coverage === undefined} onclick={confirm} variant="primary">{m.issues_confirm_coverage()}</Button>
    {:else}
      <Button disabled={busy} onclick={() => resolve(false)}>{m.issues_download_release()}</Button>
      <Button disabled={busy} onclick={() => resolve(true)} variant="danger">{m.issues_download_release_blocklist()}</Button>
    {/if}
  {/snippet}
</Dialog>

<style>
  .context {
    white-space: pre-line;
    overflow-wrap: anywhere;
  }

  .subject {
    color: var(--text-muted);
    overflow-wrap: anywhere;
  }

  .episodes {
    display: grid;
    gap: var(--s-2);
    max-height: 14rem;
    overflow: auto;
  }

  .episodes label {
    display: flex;
    gap: var(--s-2);
    align-items: center;
  }
</style>
