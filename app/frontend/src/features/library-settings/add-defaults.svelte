<script lang="ts">
  import { clone, create } from '@bufbuild/protobuf'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import CheckRow from '@/components/ui/forms/check-row/check-row.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { connectMessage } from '@/features/issues/connect-message'
  import {
    LibraryAddDefaultsSchema,
    LibraryMediaKind,
    MinimumAvailability,
    MovieAddDefaultsSchema,
    SeriesAddDefaultsSchema,
  } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryAddDefaults, LibrarySettingsService, MovieAddDefaults, RootFolder, SeriesAddDefaults } from '@/gen/armadarr/v1/library_pb'
  import { ProfileMediaKind } from '@/gen/armadarr/v1/profiles_pb'
  import type { ProfileService, QualityProfileSummary } from '@/gen/armadarr/v1/profiles_pb'

  interface Props {
    profiles: Client<typeof ProfileService>
    roots: readonly RootFolder[]
    settings: Client<typeof LibrarySettingsService>
  }

  const { profiles, roots, settings }: Props = $props()

  // Unset values stay unset until the operator changes them: the server falls back to the values shown.
  const unset = { label: 'Not set', value: '0' }
  const availabilities = [
    { label: 'Announced', value: MinimumAvailability.ANNOUNCED },
    { label: 'In cinemas', value: MinimumAvailability.IN_CINEMAS },
    { label: 'Released', value: MinimumAvailability.RELEASED },
  ]

  let draft = $state.raw<LibraryAddDefaults>()
  let choices = $state.raw<{ movie: readonly QualityProfileSummary[]; series: readonly QualityProfileSummary[] }>()
  let loadFailure = $state<string>()
  let saveFailure = $state<string>()

  const load = async () => {
    try {
      const [{ configured }, movie, series] = await Promise.all([
        settings.getAddDefaults({}),
        profiles.listQualityProfiles({ mediaKind: ProfileMediaKind.MOVIE }),
        profiles.listQualityProfiles({ mediaKind: ProfileMediaKind.SERIES }),
      ])
      draft = configured ?? create(LibraryAddDefaultsSchema)
      choices = { movie: movie.profiles, series: series.profiles }
      loadFailure = undefined
    } catch (error) {
      loadFailure = connectMessage(error)
    }
  }

  // A deleted root folder may have left the defaults.
  $effect(() => {
    void roots
    void load()
  })

  const save = async (defaults: LibraryAddDefaults) => {
    saveFailure = undefined
    try {
      await settings.updateAddDefaults({ defaults })
      showToast('Saved')
    } catch (error) {
      saveFailure = connectMessage(error)
      await load()
    }
  }

  // One save at a time, so that the last change is the one the server keeps.
  let saving = Promise.resolve()
  const change = (apply: (next: { movie: MovieAddDefaults; series: SeriesAddDefaults }) => void) => {
    if (draft === undefined) {
      return
    }
    const next = clone(LibraryAddDefaultsSchema, draft)
    next.movie ??= create(MovieAddDefaultsSchema)
    next.series ??= create(SeriesAddDefaultsSchema)
    apply({ movie: next.movie, series: next.series })
    draft = next
    saving = saving.then(() => save(next))
  }

  const rootOptions = (kind: LibraryMediaKind) => [
    unset,
    ...roots.filter((root) => root.mediaKind === kind).map((root) => ({ label: root.path, value: String(root.id) })),
  ]
  const profileOptions = (available: readonly QualityProfileSummary[]) => [
    unset,
    ...available.map((profile) => ({ label: profile.name, value: String(profile.id) })),
  ]
  const selected = (options: readonly { value: string }[], id: number | undefined) =>
    options.find(({ value }) => value === String(id))?.value ?? unset.value

  const movieRoots = $derived(rootOptions(LibraryMediaKind.MOVIE))
  const seriesRoots = $derived(rootOptions(LibraryMediaKind.SERIES))
  const movieProfiles = $derived(profileOptions(choices?.movie ?? []))
  const seriesProfiles = $derived(profileOptions(choices?.series ?? []))

  const movie = $derived(draft?.movie)
  const series = $derived(draft?.series)
</script>

<Panel title="Defaults for new titles">
  {#if loadFailure !== undefined}
    <div class="notice">
      <Banner>
        <p><b>The defaults could not be loaded.</b></p>
        <p>{loadFailure}</p>
      </Banner>
      <span class="retry"><Button onclick={load}>Try again</Button></span>
    </div>
  {:else if draft === undefined || choices === undefined}
    <div aria-busy="true" class="notice"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else}
    <div class="fields">
      <p class="hint">A title found by a scan keeps the root folder it is in and takes the other values.</p>
      <h3>Movies</h3>
      <div class="three">
        <SelectField
          label="Movie root folder"
          options={movieRoots}
          bind:value={() => selected(movieRoots, movie?.rootFolderId), (value) => change((next) => (next.movie.rootFolderId = Number(value)))}
        />
        <SelectField
          label="Movie quality profile"
          options={movieProfiles}
          bind:value={
            () => selected(movieProfiles, movie?.qualityProfileId), (value) => change((next) => (next.movie.qualityProfileId = Number(value)))
          }
        />
        <SelectField
          label="Minimum availability"
          options={availabilities.map((option) => ({ label: option.label, value: String(option.value) }))}
          bind:value={
            () => String(movie?.minimumAvailability || MinimumAvailability.RELEASED),
            (value) => change((next) => (next.movie.minimumAvailability = Number(value)))
          }
        />
      </div>
      <h3>Series</h3>
      <div class="three">
        <SelectField
          label="Series root folder"
          options={seriesRoots}
          bind:value={() => selected(seriesRoots, series?.rootFolderId), (value) => change((next) => (next.series.rootFolderId = Number(value)))}
        />
        <SelectField
          label="Series quality profile"
          options={seriesProfiles}
          bind:value={
            () => selected(seriesProfiles, series?.qualityProfileId), (value) => change((next) => (next.series.qualityProfileId = Number(value)))
          }
        />
        <CheckRow
          title="Season folders"
          bind:checked={() => series?.seasonFolder ?? true, (checked) => change((next) => (next.series.seasonFolder = checked))}
        />
      </div>
      {#if saveFailure !== undefined}<p class="error" role="alert">{saveFailure}</p>{/if}
    </div>
  {/if}
</Panel>

<style>
  .notice {
    display: grid;
    gap: var(--s-3);
    padding: var(--s-5);
  }

  .retry {
    justify-self: start;
  }

  .fields {
    display: grid;
    gap: var(--s-4);
    padding: var(--s-4) var(--s-5) var(--s-5);
  }

  .hint {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  h3 {
    font: var(--t-subhead);
    font-weight: 600;
  }

  .three {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: var(--s-3);
    align-items: end;
  }

  .error {
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  @media (max-width: 640px) {
    .three {
      grid-template-columns: 1fr;
    }
  }
</style>
