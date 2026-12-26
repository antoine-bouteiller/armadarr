<script lang="ts">
  import { page } from '$app/state'
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'
  import type { ComponentProps, Snippet } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Refresh from '@/components/ui/data-display/icons/refresh.svelte'
  import Sliders from '@/components/ui/data-display/icons/sliders.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { GrabbingService } from '@/gen/armadarr/v1/grabbing_pb'
  import { LibraryMediaKind, SeriesType } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryMediaFile, LibraryService, PreviewRemoveSeasonResponse, Series } from '@/gen/armadarr/v1/library_pb'
  import { ProfileMediaKind } from '@/gen/armadarr/v1/profiles_pb'
  import type { ProfileService, QualityProfileSummary } from '@/gen/armadarr/v1/profiles_pb'
  import type { SubtitlesService } from '@/gen/armadarr/v1/subtitles_pb'
  import { subtitlesClient } from '@/lib/client/api'
  import { grabbingClient } from '@/lib/client/grabbing-api'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'
  import { getLocale } from '@/lib/paraglide/runtime'

  import { seriesTypeOptions } from './availability'
  import DeleteTitleDialog from './delete-title-dialog.svelte'
  import { episodeCode, seasonName } from './format'
  import ReleaseSearch from './release-search.svelte'
  import RemoveSeasonDialog from './remove-season-dialog.svelte'
  import SeasonRow from './season-row.svelte'
  import { mediaTarget } from './title-id'
  import TitleIssues from './title-issues.svelte'
  import type { LibraryParts } from './title-parts'
  import TitleSettings from './title-settings.svelte'
  import TitleState from './title-state.svelte'

  interface Props {
    /** Places the parts of the library block in the title page. */
    children: Snippet<[LibraryParts]>
    client: Client<typeof LibraryService>
    grabbing?: Client<typeof GrabbingService>
    id: number
    /** Called after the series or its metadata changed, so the page can read what it shows again. */
    onchange?: () => void
    /** Called once the series was deleted, to leave its page. */
    ondeleted: () => void
    onmissing?: () => void
    profiles: Client<typeof ProfileService>
    /** The seasons a request waits for. */
    requested?: readonly number[]
    subtitles?: Client<typeof SubtitlesService>
  }

  interface Removal {
    /** Said when the list changed since the operator last saw it. */
    notice?: string
    preview: PreviewRemoveSeasonResponse
    season: number
  }

  const {
    children,
    client,
    grabbing = grabbingClient,
    id,
    onchange,
    ondeleted,
    onmissing,
    profiles,
    requested = [],
    subtitles = subtitlesClient,
  }: Props = $props()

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
  let editing = $state(false)
  let previewing = $state<number>()
  let removal = $state.raw<Removal>()
  let search = $state.raw<Pick<ComponentProps<typeof ReleaseSearch>, 'label' | 'target'>>()
  const openSeasons = new SvelteSet<number>()
  const openEpisodes = new SvelteSet<string>()

  const markMissing = () => {
    const wasGone = gone
    series = undefined
    gone = true
    failure = undefined
    if (!wasGone) {
      onmissing?.()
    }
  }

  let latest = 0
  // An older read must not undo a newer one on screen.
  const load = async (signal?: AbortSignal) => {
    latest += 1
    const mine = latest
    const current = () => mine === latest && !signal?.aborted
    try {
      const response = await client.getSeries({ id }, { signal })
      if (current()) {
        const { series: loaded } = response
        series = loaded
        gone = loaded === undefined
        failure = undefined
        profile = String(loaded?.qualityProfileId ?? '')
        seriesType = String(loaded?.seriesType ?? SeriesType.UNSPECIFIED)
        languageOverride = loaded?.originalLanguageOverride ?? ''
      }
    } catch (error) {
      if (current()) {
        if (ConnectError.from(error).code === Code.NotFound) {
          markMissing()
        } else if (signal === undefined) {
          gone = false
          failure = connectMessage(error)
        }
      }
      // A read during search recovery reports its failure in the dialog, so the operator can retry it there.
      if (signal !== undefined) {
        throw error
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

  /** Reads the series again, as after a request that changed it. */
  export const reload = () => load()

  const summary = $derived(series?.summary)
  const title = $derived(summary?.title ?? '')
  // Specials sort after the numbered seasons.
  const seasons = $derived(series?.seasons.toSorted((first, second) => (first.number || Infinity) - (second.number || Infinity)) ?? [])
  const files = $derived(new Map<number, LibraryMediaFile>(series?.files.map((file) => [file.id, file])))
  const fileEpisodes = $derived(
    Map.groupBy(
      seasons.flatMap(({ episodes, number: season }) =>
        episodes.filter(({ fileId }) => fileId !== 0).map(({ fileId, number: episode }) => ({ episode, fileId, season }))
      ),
      ({ fileId }) => fileId
    )
  )
  const episodeForFile = (fileId: number) => {
    const links = fileEpisodes.get(fileId)
    return links?.length === 1 ? links[0] : undefined
  }

  let expandedUrl: typeof page.url | undefined = undefined
  $effect(() => {
    const { url } = page
    if (expandedUrl === url) {
      return
    }
    expandedUrl = undefined
    const target = mediaTarget(url)
    if (target === undefined || !files.has(target)) {
      return
    }
    const match = episodeForFile(target)
    // A shared legacy video does not identify one episode.
    if (match !== undefined) {
      // A title reload must not reopen a card the user has since collapsed.
      expandedUrl = url
      const { episode, season } = match
      openSeasons.add(season)
      openEpisodes.add(`${season}/${episode}`)
    }
  })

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
    onchange?.()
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
    onchange?.()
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
    onchange?.()
  }
</script>

{#snippet actions()}
  {#if series !== undefined}
    <Button disabled={refreshing} onclick={refresh} size="sm" title={m.library_refresh_metadata()}>
      <Refresh size="sm" /><span class="secondary">{m.library_refresh_metadata()}</span>
    </Button>
    <Button onclick={() => (deleting = true)} size="sm" title={m.common_delete()}>
      <Trash size="sm" /><span class="secondary">{m.common_delete()}</span>
    </Button>
  {/if}
{/snippet}

{#snippet issues()}
  {#if series !== undefined}<TitleIssues here="/tv/{series.tmdbId}" issues={series.issues} />{/if}
{/snippet}

{#snippet main()}
  <TitleState
    {failure}
    gone={gone ? { text: m.library_may_be_deleted(), title: m.library_not_in_library() } : undefined}
    loading={series === undefined}
    onretry={() => load()}
    unreadable={m.library_title_unreadable()}
  >
    <Panel title={m.library_seasons()}>
      <p class="hint">{m.library_wanted_season_hint()}</p>
      {#each seasons as season (season.number)}
        <SeasonRow
          canManageSubtitles={(fileId) => episodeForFile(fileId) !== undefined}
          {files}
          onreload={reload}
          onRemove={() => startRemoval(season.number)}
          onSearch={() =>
            (search = {
              label: `${title} · ${seasonName(season.number)}`,
              target: { case: 'season', value: { seasonNumber: season.number, seriesId: id } },
            })
          }
          onSearchEpisode={(episode) =>
            (search = {
              label: `${title} · ${episodeCode(season.number, episode.number)} · ${episode.title}`,
              target: { case: 'episodeId', value: episode.id },
            })
          }
          onToggleEpisode={(key) => toggle(openEpisodes, key)}
          onToggleSeason={() => toggle(openSeasons, season.number)}
          open={openSeasons.has(season.number)}
          {openEpisodes}
          previewing={previewing === season.number}
          requested={requested.includes(season.number)}
          {season}
          {subtitles}
        />
      {/each}
    </Panel>
  </TitleState>
{/snippet}

{#snippet settings()}
  {#if series !== undefined}
    <Button aria-label={m.library_settings()} onclick={() => (editing = true)} size="icon" title={m.library_settings()} variant="ghost">
      <Sliders />
    </Button>
  {/if}
{/snippet}

{@render children({ actions, folder: series?.path, issues, main, overview: series?.overviews[getLocale()] || series?.overview, settings })}
{#if editing && series !== undefined}
  <TitleSettings
    bind:languageOverride
    onchange={save}
    onclose={() => (editing = false)}
    {profilesFailure}
    bind:profile
    profiles={qualityProfiles}
    tmdbLanguage={series.tmdbOriginalLanguage}
  >
    {#snippet extra()}
      <SelectField label={m.library_series_type()} options={seriesTypeOptions()} bind:value={seriesType} />
    {/snippet}
  </TitleSettings>
{/if}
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
{#if deleting && series !== undefined}
  <DeleteTitleDialog onclose={() => (deleting = false)} onconfirm={confirmDelete} path={series.path} {title} />
{/if}

<style>
  .hint {
    padding: var(--s-3) var(--s-5);
    color: var(--text-muted);
    font: var(--t-footnote);
  }
</style>
