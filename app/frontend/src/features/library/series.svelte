<script lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'
  import type { ComponentProps } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { GrabbingService } from '@/gen/armadarr/v1/grabbing_pb'
  import { LibraryAvailability, LibraryMediaKind, SeriesStatus, SeriesType } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryMediaFile, LibraryService, PreviewRemoveSeasonResponse, Series } from '@/gen/armadarr/v1/library_pb'
  import { ProfileMediaKind } from '@/gen/armadarr/v1/profiles_pb'
  import type { ProfileService, QualityProfileSummary } from '@/gen/armadarr/v1/profiles_pb'
  import { grabbingClient } from '@/lib/client/grabbing-api'
  import { m } from '@/lib/paraglide/messages'

  import { availability, seriesStatusLabel, seriesTypeOptions } from './availability'
  import { connectMessage } from './connect-message'
  import DeleteTitleDialog from './delete-title-dialog.svelte'
  import { episodeCode, seasonName } from './format'
  import { languageName } from './media-format'
  import ReleaseSearch from './release-search.svelte'
  import RemoveSeasonDialog from './remove-season-dialog.svelte'
  import SeasonRow from './season-row.svelte'
  import TitleFrame from './title-frame.svelte'
  import TitleHeader from './title-header.svelte'
  import TitleIssues from './title-issues.svelte'
  import TitleSettings from './title-settings.svelte'

  interface Props {
    client: Client<typeof LibraryService>
    grabbing?: Client<typeof GrabbingService>
    id: number
    /** Called once the series was deleted, to leave its page. */
    ondeleted: () => void
    profiles: Client<typeof ProfileService>
  }

  interface Removal {
    /** Said when the list changed since the operator last saw it. */
    notice?: string
    preview: PreviewRemoveSeasonResponse
    season: number
  }

  const { client, grabbing = grabbingClient, id, ondeleted, profiles }: Props = $props()

  let series = $state.raw<Series>()
  let gone = $state(false)
  let failure = $state<string>()
  let qualityProfiles = $state.raw<readonly QualityProfileSummary[]>([])
  let profilesFailure = $state<string>()
  let profile = $state('')
  let seriesType = $state('')
  let languageOverride = $state('')
  let refreshing = $state(false)
  let deleting = $state(false)
  let previewing = $state<number>()
  let removal = $state.raw<Removal>()
  let search = $state.raw<Pick<ComponentProps<typeof ReleaseSearch>, 'label' | 'target'>>()
  const openSeasons = new SvelteSet<number>()
  const openEpisodes = new SvelteSet<string>()

  let latest = 0
  // An older read must not undo a newer one on screen.
  const load = async (signal?: AbortSignal) => {
    latest += 1
    const mine = latest
    try {
      const response = await client.getSeries({ id }, { signal })
      if (mine === latest && !signal?.aborted) {
        const { series: loaded } = response
        series = loaded
        gone = loaded === undefined
        failure = undefined
        profile = String(loaded?.qualityProfileId ?? '')
        seriesType = String(loaded?.seriesType ?? SeriesType.UNSPECIFIED)
        languageOverride = loaded?.originalLanguageOverride ?? ''
      }
    } catch (error) {
      // A read during search recovery reports its failure in the dialog, so the operator can retry it there.
      if (signal !== undefined) {
        throw error
      }
      if (mine === latest) {
        gone = ConnectError.from(error).code === Code.NotFound
        failure = gone ? undefined : connectMessage(error)
      }
    }
  }

  const loadProfiles = async () => {
    try {
      const response = await profiles.listQualityProfiles({ mediaKind: ProfileMediaKind.SERIES })
      qualityProfiles = response.profiles
      profilesFailure = undefined
    } catch (error) {
      profilesFailure = connectMessage(error)
    }
  }

  $effect(() => {
    void load()
    void loadProfiles()
  })

  const summary = $derived(series?.summary)
  const title = $derived(summary?.title ?? '')
  const path = $derived(`/series/${id}`)
  // Specials sort after the numbered seasons.
  const seasons = $derived(series?.seasons.toSorted((first, second) => (first.number || Infinity) - (second.number || Infinity)) ?? [])
  const files = $derived(new Map<number, LibraryMediaFile>(series?.files.map((file) => [file.id, file])))

  const toggle = <Key>(set: SvelteSet<Key>, key: Key) => {
    if (!set.delete(key)) {
      set.add(key)
    }
  }

  const save = async () => {
    if (series === undefined) {
      return
    }
    try {
      await client.updateSeries({ id, originalLanguageOverride: languageOverride, qualityProfileId: Number(profile), seriesType: Number(seriesType) })
      showToast(m.library_saved())
    } catch (error) {
      showToast(m.library_not_saved({ error: connectMessage(error) }), 'error')
    }
    await load()
  }

  const refresh = async () => {
    refreshing = true
    try {
      await client.refreshTitle({ id, mediaKind: LibraryMediaKind.SERIES })
      showToast(m.library_refreshed({ title }))
    } catch (error) {
      showToast(m.library_not_refreshed({ error: connectMessage(error) }), 'error')
    }
    await load()
    refreshing = false
  }

  const confirmDelete = async () => {
    const confirmedPath = series?.path ?? ''
    try {
      await client.deleteTitle({ confirmedPath, id, mediaKind: LibraryMediaKind.SERIES })
    } catch (error) {
      const { code } = ConnectError.from(error)
      if (code === Code.NotFound) {
        deleting = false
        await load()
        return undefined
      }
      if (code === Code.FailedPrecondition) {
        // The folder moved since the dialog opened. The dialog now names the new path.
        await load()
        return series?.path === confirmedPath ? connectMessage(error) : m.library_folder_changed()
      }
      return connectMessage(error)
    }
    showToast(m.library_deleted({ title }))
    ondeleted()
    return undefined
  }

  // The dialog opens only on a preview, so a season that cannot be previewed is not offered for removal.
  const startRemoval = async (season: number) => {
    previewing = season
    try {
      removal = { preview: await client.previewRemoveSeason({ seasonNumber: season, seriesId: id }), season }
    } catch (error) {
      showToast(m.library_cannot_remove_season({ error: connectMessage(error), season: seasonName(season) }), 'error')
      const { code } = ConnectError.from(error)
      if (code === Code.NotFound || code === Code.FailedPrecondition) {
        await load()
      }
    }
    previewing = undefined
  }

  const confirmRemoval = async () => {
    if (removal === undefined) {
      return
    }
    const { preview, season } = removal
    try {
      await client.removeSeason({ previewToken: preview.previewToken, seasonNumber: season, seriesId: id })
      showToast(m.library_season_removed({ season: seasonName(season), title }))
      removal = undefined
    } catch (error) {
      if (ConnectError.from(error).code === Code.FailedPrecondition) {
        // The files changed since the preview, or the season is no longer selected. A new preview tells which.
        try {
          removal = {
            notice: m.library_season_changed_notice(),
            preview: await client.previewRemoveSeason({ seasonNumber: season, seriesId: id }),
            season,
          }
          return
        } catch (previewError) {
          showToast(m.library_cannot_remove_season({ error: connectMessage(previewError), season: seasonName(season) }), 'error')
        }
      } else {
        showToast(m.library_season_not_fully_removed({ error: connectMessage(error), season: seasonName(season) }), 'error')
      }
      removal = undefined
    }
    await load()
  }

  const status = $derived(availability(summary?.availability ?? LibraryAvailability.UNSPECIFIED))
  const facts = $derived(
    series === undefined
      ? []
      : [
          summary?.year ? String(summary.year) : '',
          seriesStatusLabel(summary?.status ?? SeriesStatus.UNSPECIFIED),
          series.runtimeMinutes > 0 ? m.library_runtime_minutes({ minutes: series.runtimeMinutes }) : '',
        ].filter((fact) => fact !== '')
  )
</script>

<svelte:head><title>{m.library_page_title({ title: title === '' ? m.library_series() : title })}</title></svelte:head>

<TitleFrame back={{ href: '/series', label: m.library_series() }} {failure} {gone} loading={series === undefined} onretry={() => load()}>
  {#if series !== undefined && summary !== undefined}
    <TitleHeader
      {facts}
      language={series.originalLanguage === '' ? '' : languageName(series.originalLanguage)}
      overview={series.overview}
      posterPath={summary.posterPath}
      rating={series.tmdbRating}
      {status}
      {title}
    >
      {#snippet actions()}
        <Button disabled={refreshing} onclick={refresh} size="sm">{m.library_refresh_metadata()}</Button>
        <Button onclick={() => (deleting = true)} size="sm"><Trash size="sm" />{m.common_delete()}</Button>
      {/snippet}
    </TitleHeader>
    <TitleIssues here={path} issues={series.issues} />
    <div class="body">
      <Panel title={m.library_seasons()}>
        <p class="hint">{m.library_wanted_season_hint()}</p>
        {#each seasons as season (season.number)}
          <SeasonRow
            {files}
            onRemove={() => startRemoval(season.number)}
            onSearch={() =>
              (search = {
                label: `${title} · ${seasonName(season.number)}`,
                target: { case: 'season', value: { seasonNumber: season.number, seriesId: id } },
              })}
            onSearchEpisode={(episode) =>
              (search = {
                label: `${title} · ${episodeCode(season.number, episode.number)} · ${episode.title}`,
                target: { case: 'episodeId', value: episode.id },
              })}
            onToggleEpisode={(key) => toggle(openEpisodes, key)}
            onToggleSeason={() => toggle(openSeasons, season.number)}
            open={openSeasons.has(season.number)}
            {openEpisodes}
            previewing={previewing === season.number}
            {season}
          />
        {/each}
      </Panel>
      <TitleSettings
        folder={series.path}
        bind:languageOverride
        onchange={save}
        {profilesFailure}
        providers={[
          { href: `https://www.themoviedb.org/tv/${series.tmdbId}`, label: 'TMDB', value: series.tmdbId },
          { label: 'TVDB', value: series.tvdbId },
        ]}
        bind:profile
        profiles={qualityProfiles}
        tmdbLanguage={series.tmdbOriginalLanguage}
      >
        {#snippet extra()}
          <SelectField label={m.library_series_type()} options={seriesTypeOptions()} bind:value={seriesType} />
        {/snippet}
      </TitleSettings>
    </div>
    {#if search !== undefined}
      <ReleaseSearch
        client={grabbing}
        label={search.label}
        onclose={() => (search = undefined)}
        onreloadseasons={load}
        {seasons}
        target={search.target}
      />
    {/if}
    {#if removal !== undefined}
      <RemoveSeasonDialog
        notice={removal.notice}
        onclose={() => (removal = undefined)}
        onconfirm={confirmRemoval}
        paths={removal.preview.paths}
        season={seasonName(removal.season)}
        sharedVideo={removal.preview.sharedVideo}
        {title}
      />
    {/if}
    {#if deleting}
      <DeleteTitleDialog onclose={() => (deleting = false)} onconfirm={confirmDelete} path={series.path} {title} />
    {/if}
  {/if}
</TitleFrame>

<style>
  .body {
    display: grid;
    grid-template-columns: minmax(0, 1.6fr) minmax(280px, 1fr);
    gap: var(--s-5);
    align-items: start;
  }

  .hint {
    padding: var(--s-3) var(--s-5);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  @media (max-width: 1100px) {
    .body {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
