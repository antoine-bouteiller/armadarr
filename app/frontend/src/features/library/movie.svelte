<script lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'
  import type { Snippet } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import File from '@/components/ui/data-display/icons/file.svelte'
  import Refresh from '@/components/ui/data-display/icons/refresh.svelte'
  import Search from '@/components/ui/data-display/icons/search.svelte'
  import Sliders from '@/components/ui/data-display/icons/sliders.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { GrabbingService } from '@/gen/armadarr/v1/grabbing_pb'
  import { LibraryMediaKind, MinimumAvailability } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryService, Movie } from '@/gen/armadarr/v1/library_pb'
  import { ProfileMediaKind } from '@/gen/armadarr/v1/profiles_pb'
  import type { ProfileService, QualityProfileSummary } from '@/gen/armadarr/v1/profiles_pb'
  import type { SubtitlesService } from '@/gen/armadarr/v1/subtitles_pb'
  import { subtitlesClient } from '@/lib/client/api'
  import { grabbingClient } from '@/lib/client/grabbing-api'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'
  import { getLocale } from '@/lib/paraglide/runtime'

  import { minimumAvailabilityOptions } from './availability'
  import DeleteTitleDialog from './delete-title-dialog.svelte'
  import MediaFileCard from './media-file-card.svelte'
  import ReleaseSearch from './release-search.svelte'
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
    /** Called after the movie or its metadata changed, so the page can read what it shows again. */
    onchange?: () => void
    /** Called once the movie was deleted, to leave its page. */
    ondeleted: () => void
    onmissing?: () => void
    profiles: Client<typeof ProfileService>
    subtitles?: Client<typeof SubtitlesService>
  }

  const { children, client, grabbing = grabbingClient, id, onchange, ondeleted, onmissing, profiles, subtitles = subtitlesClient }: Props = $props()

  let movie = $state.raw<Movie>()
  let gone = $state(false)
  let failure = $state<string>()
  let qualityProfiles = $state.raw<readonly QualityProfileSummary[]>([])
  let profilesFailure = $state<string>()
  let profile = $state('')
  let minimum = $state('')
  let languageOverride = $state('')
  let refreshing = $state(false)
  let deleting = $state(false)
  let searching = $state(false)
  let editing = $state(false)

  let latest = 0
  // An older read must not undo a newer one on screen.
  const load = async () => {
    latest += 1
    const mine = latest
    try {
      const response = await client.getMovie({ id })
      if (mine === latest) {
        const { movie: loaded } = response
        movie = loaded
        gone = loaded === undefined
        failure = undefined
        profile = String(loaded?.qualityProfileId ?? '')
        minimum = String(loaded?.minimumAvailability ?? MinimumAvailability.UNSPECIFIED)
        languageOverride = loaded?.originalLanguageOverride ?? ''
      }
    } catch (error) {
      if (mine === latest) {
        const wasGone = gone
        gone = ConnectError.from(error).code === Code.NotFound
        failure = gone ? undefined : connectMessage(error)
        if (gone) {
          movie = undefined
          if (!wasGone) {
            onmissing?.()
          }
        }
      }
    }
  }

  const loadProfiles = async () => {
    try {
      const response = await profiles.listQualityProfiles({ mediaKind: ProfileMediaKind.MOVIE })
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

  /** Reads the movie again, as after a request that changed it. */
  export const reload = () => load()

  const summary = $derived(movie?.summary)
  const title = $derived(summary?.title ?? '')

  // The stored values return on screen when the server refuses a change.
  const save = async () => {
    if (movie === undefined) {
      return
    }
    try {
      await client.updateMovie({
        id,
        minimumAvailability: Number(minimum),
        originalLanguageOverride: languageOverride,
        qualityProfileId: Number(profile),
      })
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
      await client.refreshTitle({ id, mediaKind: LibraryMediaKind.MOVIE })
      showToast(m.library_refreshed({ title }))
    } catch (error) {
      showToast(m.library_not_refreshed({ error: connectMessage(error) }), 'error')
    }
    // A failed refresh reports an issue, which the page shows once it reads the movie again.
    await load()
    onchange?.()
    refreshing = false
  }

  const confirmDelete = async () => {
    const confirmedPath = movie?.path ?? ''
    try {
      await client.deleteTitle({ confirmedPath, id, mediaKind: LibraryMediaKind.MOVIE })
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
        return movie?.path === confirmedPath ? connectMessage(error) : m.library_folder_changed()
      }
      return connectMessage(error)
    }
    showToast(m.library_deleted({ title }))
    ondeleted()
    return undefined
  }
</script>

{#snippet actions()}
  {#if movie !== undefined}
    <span class="primary">
      <Button onclick={() => (searching = true)} size="sm"><Search size="sm" />{m.library_interactive_search()}</Button>
    </span>
    <Button disabled={refreshing} onclick={refresh} size="sm" title={m.library_refresh_metadata()}>
      <Refresh size="sm" /><span class="secondary">{m.library_refresh_metadata()}</span>
    </Button>
    <Button onclick={() => (deleting = true)} size="sm" title={m.common_delete()}>
      <Trash size="sm" /><span class="secondary">{m.common_delete()}</span>
    </Button>
  {/if}
{/snippet}

{#snippet issues()}
  {#if movie !== undefined}<TitleIssues here="/movie/{movie.tmdbId}" issues={movie.issues} />{/if}
{/snippet}

{#snippet main()}
  <TitleState
    {failure}
    gone={gone ? { text: m.library_may_be_deleted(), title: m.library_not_in_library() } : undefined}
    loading={movie === undefined}
    onretry={load}
    unreadable={m.library_title_unreadable()}
  >
    {#if movie?.file !== undefined}
      <MediaFileCard client={subtitles} file={movie.file} onreload={reload} />
    {:else}
      <Panel aria-label={m.library_media()}>
        <EmptyState title={m.library_no_file()}>
          {#snippet icon()}<File />{/snippet}
          {summary?.missing ? m.library_movie_missing_hint() : m.library_movie_unavailable_hint()}
        </EmptyState>
      </Panel>
    {/if}
  </TitleState>
{/snippet}

{#snippet settings()}
  {#if movie !== undefined}
    <Button aria-label={m.library_settings()} onclick={() => (editing = true)} size="icon" title={m.library_settings()} variant="ghost">
      <Sliders />
    </Button>
  {/if}
{/snippet}

{@render children({ actions, folder: movie?.path, issues, main, overview: movie?.overviews[getLocale()] || movie?.overview, settings })}
{#if editing && movie !== undefined}
  <TitleSettings
    bind:languageOverride
    onchange={save}
    onclose={() => (editing = false)}
    {profilesFailure}
    bind:profile
    profiles={qualityProfiles}
    tmdbLanguage={movie.tmdbOriginalLanguage}
  >
    {#snippet extra()}
      <SelectField label={m.library_minimum_availability()} options={minimumAvailabilityOptions()} bind:value={minimum} />
    {/snippet}
  </TitleSettings>
{/if}
{#if searching && summary !== undefined}
  <ReleaseSearch
    client={grabbing}
    label={summary.year ? `${title} · ${summary.year}` : title}
    onclose={() => (searching = false)}
    target={{ case: 'movieId', value: id }}
  />
{/if}
{#if deleting && movie !== undefined}
  <DeleteTitleDialog onclose={() => (deleting = false)} onconfirm={confirmDelete} path={movie.path} {title} />
{/if}

<style></style>
