<script lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import File from '@/components/ui/data-display/icons/file.svelte'
  import Refresh from '@/components/ui/data-display/icons/refresh.svelte'
  import Search from '@/components/ui/data-display/icons/search.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import type { GrabbingService } from '@/gen/armadarr/v1/grabbing_pb'
  import { LibraryMediaKind, MinimumAvailability } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryService, Movie } from '@/gen/armadarr/v1/library_pb'
  import { ProfileMediaKind } from '@/gen/armadarr/v1/profiles_pb'
  import type { ProfileService, QualityProfileSummary } from '@/gen/armadarr/v1/profiles_pb'
  import { grabbingClient } from '@/lib/client/grabbing-api'
  import { m } from '@/lib/paraglide/messages'

  import { minimumAvailabilityOptions } from './availability'
  import { connectMessage } from './connect-message'
  import DeleteTitleDialog from './delete-title-dialog.svelte'
  import MediaFileCard from './media-file-card.svelte'
  import { languageName } from './media-format'
  import ReleaseSearch from './release-search.svelte'
  import TitleFrame from './title-frame.svelte'
  import TitleHeader from './title-header.svelte'
  import TitleIssues from './title-issues.svelte'
  import TitleSettings from './title-settings.svelte'

  interface Props {
    client: Client<typeof LibraryService>
    grabbing?: Client<typeof GrabbingService>
    id: number
    /** Called once the movie was deleted, to leave its page. */
    ondeleted: () => void
    profiles: Client<typeof ProfileService>
  }

  const { client, grabbing = grabbingClient, id, ondeleted, profiles }: Props = $props()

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
        gone = ConnectError.from(error).code === Code.NotFound
        failure = gone ? undefined : connectMessage(error)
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

  const summary = $derived(movie?.summary)
  const title = $derived(summary?.title ?? '')
  const path = $derived(`/movies/${id}`)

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

  const status = $derived.by(() => {
    if (movie?.file !== undefined) {
      return { label: m.library_in_library(), tone: 'ok' } as const
    }
    return summary?.missing
      ? ({ label: m.library_availability_missing(), tone: 'fail' } as const)
      : ({ label: m.library_not_available_yet(), tone: 'idle' } as const)
  })
  const facts = $derived(
    movie === undefined
      ? []
      : [
          summary?.year ? String(summary.year) : '',
          movie.runtimeMinutes > 0 ? m.library_runtime_minutes({ minutes: movie.runtimeMinutes }) : '',
        ].filter((fact) => fact !== '')
  )
</script>

<svelte:head><title>{m.library_page_title({ title: title === '' ? m.library_movie() : title })}</title></svelte:head>

<TitleFrame back={{ href: '/movies', label: m.library_movies() }} {failure} {gone} loading={movie === undefined} onretry={load}>
  {#if movie !== undefined && summary !== undefined}
    <TitleHeader
      {facts}
      language={movie.originalLanguage === '' ? '' : languageName(movie.originalLanguage)}
      overview={movie.overview}
      posterPath={summary.posterPath}
      rating={movie.tmdbRating}
      {status}
      {title}
    >
      {#snippet actions()}
        <span class="primary"><Button onclick={() => (searching = true)} size="sm"><Search size="sm" />{m.library_interactive_search()}</Button></span
        >
        <Button disabled={refreshing} onclick={refresh} size="sm" title={m.library_refresh_metadata()}
          ><Refresh size="sm" /><span class="secondary">{m.library_refresh_metadata()}</span></Button
        >
        <Button onclick={() => (deleting = true)} size="sm" title={m.common_delete()}
          ><Trash size="sm" /><span class="secondary">{m.common_delete()}</span></Button
        >
      {/snippet}
    </TitleHeader>
    <TitleIssues here={path} issues={movie.issues} />
    <div class="body">
      {#if movie.file !== undefined}
        <MediaFileCard file={movie.file} />
      {:else}
        <section aria-label={m.library_media()} class="none">
          <EmptyState title={m.library_no_file()}>
            {#snippet icon()}<File />{/snippet}
            {summary.missing ? m.library_movie_missing_hint() : m.library_movie_unavailable_hint()}
          </EmptyState>
        </section>
      {/if}
      <TitleSettings
        folder={movie.path}
        bind:languageOverride
        onchange={save}
        {profilesFailure}
        providers={[{ href: `https://www.themoviedb.org/movie/${movie.tmdbId}`, label: 'TMDB', value: movie.tmdbId }]}
        bind:profile
        profiles={qualityProfiles}
        tmdbLanguage={movie.tmdbOriginalLanguage}
      >
        {#snippet extra()}
          <SelectField label={m.library_minimum_availability()} options={minimumAvailabilityOptions()} bind:value={minimum} />
        {/snippet}
      </TitleSettings>
    </div>
    {#if searching}
      <ReleaseSearch
        client={grabbing}
        label={summary.year ? `${title} · ${summary.year}` : title}
        onclose={() => (searching = false)}
        target={{ case: 'movieId', value: id }}
      />
    {/if}
    {#if deleting}
      <DeleteTitleDialog onclose={() => (deleting = false)} onconfirm={confirmDelete} path={movie.path} {title} />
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

  .none {
    border: 1px solid var(--line);
    border-radius: var(--r-panel);
    background: var(--surface-1);
  }

  @media (max-width: 1100px) {
    .body {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  @media (max-width: 640px) {
    .primary {
      display: flex;
      flex: 1;
    }

    .primary > :global(.button) {
      flex: 1;
    }

    .secondary {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  }
</style>
