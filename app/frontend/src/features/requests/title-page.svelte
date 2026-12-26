<script lang="ts">
  import { afterNavigate, goto, replaceState } from '$app/navigation'
  import { page } from '$app/state'
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'
  import { tick } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Add from '@/components/ui/data-display/icons/add.svelte'
  import Clock from '@/components/ui/data-display/icons/clock.svelte'
  import Play from '@/components/ui/data-display/icons/play.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import { seasonName } from '@/features/library/format'
  import Movie from '@/features/library/movie.svelte'
  import Series from '@/features/library/series.svelte'
  import TitleHeader from '@/features/library/title-header.svelte'
  import type { LibraryParts } from '@/features/library/title-parts'
  import TitleState from '@/features/library/title-state.svelte'
  import type { GrabbingService } from '@/gen/armadarr/v1/grabbing_pb'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryService, LibrarySettingsService } from '@/gen/armadarr/v1/library_pb'
  import type { ProfileService } from '@/gen/armadarr/v1/profiles_pb'
  import { TitleSeasonState } from '@/gen/armadarr/v1/requests_pb'
  import type { GetPlacementResponse, RequestAdminService, RequestService, TitlePlacement, TitleView } from '@/gen/armadarr/v1/requests_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { languageName } from '@/lib/i18n/format'
  import { m } from '@/lib/paraglide/messages'
  import { getLocale } from '@/lib/paraglide/runtime'

  import { resolveBack, titleOpener } from './back-link'
  import BackLink from './back-link.svelte'
  import CastRow from './cast-row.svelte'
  import DetailsPanel from './details-panel.svelte'
  import PosterRow from './poster-row.svelte'
  import { requestAction } from './request-action'
  import RequestDialog from './request-dialog.svelte'
  import type { RequestSelection } from './request-dialog.svelte'
  import SeasonList from './season-list.svelte'
  import { crewEntries, titleFacts, titleStatus } from './title-display'

  interface Props {
    admin: Client<typeof RequestAdminService>
    grabbing?: Client<typeof GrabbingService>
    kind: LibraryMediaKind
    library: Client<typeof LibraryService>
    profiles: Client<typeof ProfileService>
    requests: Client<typeof RequestService>
    settings: Client<typeof LibrarySettingsService>
    surface: Surface
    tmdb: number
  }

  const { admin, grabbing, kind, library, profiles, requests, settings, surface, tmdb }: Props = $props()

  const isPrivate = $derived(surface === Surface.PRIVATE)
  const movie = $derived(kind === LibraryMediaKind.MOVIE)

  let view = $state.raw<TitleView>()
  let libraryId = $state<number>()
  let defaults = $state.raw<TitlePlacement>()
  let notFound = $state(false)
  let failure = $state<string>()
  let requesting = $state(false)
  let inFlight = $state.raw<readonly number[]>()
  let stale = $state<'request' | 'placement'>()
  let requestOpener: HTMLButtonElement | undefined = undefined
  let heading = $state<HTMLHeadingElement>()
  let movieBlock = $state<{ reload: () => Promise<void> }>()
  let seriesBlock = $state<{ reload: () => Promise<void> }>()

  afterNavigate(({ from, type }) => {
    if (from !== null && type !== 'popstate' && page.state.titleOpener === undefined) {
      void replaceState(page.url.href, { ...page.state, titleOpener: titleOpener(from.url) })
    }
  })

  const settled = $derived(view !== undefined || failure !== undefined || notFound)
  const back = $derived(settled ? resolveBack({ kind, libraryBlock: libraryId !== undefined, opener: page.state.titleOpener }) : undefined)

  const applyPlacement = ({ placement }: GetPlacementResponse) => {
    const previousId = libraryId
    libraryId = placement.case === 'libraryId' ? placement.value : undefined
    defaults = placement.case === 'defaults' ? placement.value : undefined
    if (stale === 'request' && previousId === libraryId && libraryId !== undefined) {
      void movieBlock?.reload()
      void seriesBlock?.reload()
    }
  }

  let latest = 0
  // An older read must not undo a newer one on screen.
  const read = async (withPlacement = true) => {
    latest += 1
    const mine = latest
    const placementNeeded = isPrivate && (withPlacement || stale !== undefined)
    try {
      const [response, located] = await Promise.all([
        requests.getTitle({ kind, locale: getLocale(), tmdbId: tmdb }),
        placementNeeded ? admin.getPlacement({ kind, tmdbId: tmdb }) : undefined,
      ])
      if (mine !== latest) {
        return
      }
      view = response.title
      notFound = response.title === undefined
      failure = undefined
      if (located !== undefined) {
        applyPlacement(located)
      }
      stale = undefined
    } catch (error) {
      if (mine !== latest) {
        return
      }
      notFound = view === undefined && ConnectError.from(error).code === Code.NotFound
      failure = notFound ? undefined : connectMessage(error)
    }
  }

  $effect(() => {
    void read()
  })

  const action = $derived(view === undefined ? undefined : requestAction(view))
  const requestedSeasons = $derived(
    view?.seasons.filter((season) => season.state === TitleSeasonState.REQUESTED).map((season) => season.number) ?? []
  )

  const openRequest = (event: MouseEvent & { currentTarget: HTMLButtonElement }) => {
    requestOpener = event.currentTarget
    requesting = true
  }

  /** Leaves focus alone when the person moved on after dismissing the picker. */
  const restoreRequestFocus = async (pickerWasOpen: boolean) => {
    await tick()
    const active = document.activeElement
    if (!pickerWasOpen && active !== null && active !== document.body) {
      return
    }
    if (requestOpener?.isConnected && !requestOpener.disabled) {
      requestOpener.focus()
    } else {
      heading?.focus()
    }
  }

  const submit = async ({ qualityProfileId, rootFolderId, seasons }: RequestSelection) => {
    if (inFlight !== undefined || stale !== undefined) {
      return m.error_request_state_conflict()
    }
    inFlight = seasons
    const names = movie ? (view?.name ?? '') : seasons.map(seasonName).join(', ')
    try {
      await (isPrivate
        ? admin.createApprovedRequest({
            kind,
            qualityProfileId: defaults === undefined ? 0 : qualityProfileId,
            rootFolderId: defaults === undefined ? 0 : rootFolderId,
            seasons,
            tmdbId: tmdb,
          })
        : requests.createRequest({ kind, seasons, tmdbId: tmdb }))
      showToast(isPrivate ? m.title_toast_approved({ what: names }) : m.title_toast_requested({ what: names }))
    } catch (error) {
      const message = connectMessage(error)
      if (ConnectError.from(error).code !== Code.AlreadyExists) {
        inFlight = undefined
        if (requesting) {
          return message
        }
        showToast(message, 'error')
        return undefined
      }
      showToast(message, 'error')
    }
    stale = 'request'
    const wasOpen = requesting
    requesting = false
    await read()
    inFlight = undefined
    await restoreRequestFocus(wasOpen)
    return undefined
  }

  const libraryMissing = () => {
    stale ??= 'placement'
    void read()
  }
</script>

<svelte:head>
  <title>{m.library_page_title({ title: view?.name ?? (movie ? m.library_movie() : m.library_series()) })}</title>
</svelte:head>

{#snippet requestButton()}
  {#if action === 'requested'}
    <span class="primary">
      <Button disabled size="sm"><Clock size="sm" />{m.title_requested()}</Button>
    </span>
  {:else if action !== undefined}
    <span class="primary">
      <Button disabled={stale !== undefined || inFlight !== undefined} onclick={openRequest} size="sm" variant="primary">
        <Add size="sm" />{action === 'request-more' ? m.title_request_more() : m.title_request()}
      </Button>
    </span>
  {/if}
{/snippet}

{#snippet layout(title: TitleView, parts?: LibraryParts)}
  <div class="top">
    {#if back !== undefined}<BackLink target={back} />{/if}
    {@render parts?.settings()}
  </div>
  <TitleHeader
    certification={title.certification}
    crew={crewEntries(title.crew)}
    facts={titleFacts(title)}
    bind:heading
    language={title.originalLanguage === '' ? '' : languageName(title.originalLanguage)}
    overview={title.overview || (parts?.overview ?? '')}
    posterPath={title.posterPath}
    rating={title.votes > 0 ? { score: title.rating, votes: title.votes } : undefined}
    status={titleStatus(title)}
    tagline={title.tagline}
    title={title.name}
  >
    {#snippet actions()}
      {@render requestButton()}
      {#if title.plexUrl !== ''}
        <Button external href={title.plexUrl} size="sm"><Play size="sm" />{m.title_open_in_plex()}</Button>
      {/if}
      {@render parts?.actions()}
    {/snippet}
  </TitleHeader>
  {@render parts?.issues()}
  <div class={['body', { solo: parts === undefined && title.seasons.length === 0 }]}>
    {#if parts !== undefined}
      {@render parts.main()}
    {:else if title.seasons.length > 0}
      <SeasonList seasons={title.seasons} />
    {/if}
    <div class="side">
      <DetailsPanel folder={parts?.folder} {title} />
    </div>
  </div>
  <CastRow cast={title.cast} />
  <PosterRow heading={m.title_recommendations()} titles={title.recommendations} />
  <PosterRow heading={m.title_similar()} titles={title.similar} />
{/snippet}

<div class="page">
  {#if back !== undefined && view === undefined}<BackLink target={back} />{/if}
  <TitleState
    {failure}
    keepContent={view !== undefined}
    gone={notFound ? { text: movie ? m.title_not_found_movie() : m.title_not_found_series(), title: m.title_not_found() } : undefined}
    loading={view === undefined}
    onretry={() => read()}
    unreadable={view === undefined ? m.title_unreadable() : m.title_not_refreshed()}
  >
    {#if view !== undefined}
      {@const current = view}
      {#if libraryId !== undefined && movie}
        <Movie
          bind:this={movieBlock}
          client={library}
          {grabbing}
          id={libraryId}
          onchange={() => read(false)}
          ondeleted={() => void goto('/movies')}
          onmissing={libraryMissing}
          {profiles}
        >
          {#snippet children(parts)}{@render layout(current, parts)}{/snippet}
        </Movie>
      {:else if libraryId !== undefined}
        <Series
          bind:this={seriesBlock}
          client={library}
          {grabbing}
          id={libraryId}
          onchange={() => read(false)}
          ondeleted={() => void goto('/series')}
          onmissing={libraryMissing}
          {profiles}
          requested={requestedSeasons}
        >
          {#snippet children(parts)}{@render layout(current, parts)}{/snippet}
        </Series>
      {:else}
        {@render layout(current)}
      {/if}
      {#if requesting}
        <RequestDialog
          approved={isPrivate}
          {inFlight}
          onclose={() => (requesting = false)}
          onsubmit={submit}
          placement={defaults}
          {profiles}
          {settings}
          title={current}
        />
      {/if}
    {/if}
  </TitleState>
</div>

<style>
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s-5);
    min-width: 0;
  }

  .top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s-3);
  }

  /* The settings button loads after the page, so it must not change the row's height. */
  .top > :global(.button) {
    margin-block: -10px;
  }

  .body {
    display: grid;
    grid-template-columns: minmax(0, 1.6fr) minmax(280px, 1fr);
    gap: var(--s-5);
    align-items: start;
  }

  .body.solo {
    grid-template-columns: minmax(0, 560px);
  }

  .side {
    display: grid;
    gap: var(--s-5);
    min-width: 0;
  }

  @media (max-width: 1100px) {
    .body {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
