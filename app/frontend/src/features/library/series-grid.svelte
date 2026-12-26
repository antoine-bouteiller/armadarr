<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import Clock from '@/components/ui/data-display/icons/clock.svelte'
  import PosterCard from '@/components/ui/data-display/poster-card/poster-card.svelte'
  import { LibraryAvailability, LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryService, SeriesSummary } from '@/gen/armadarr/v1/library_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import { availability, seriesStatusLabel } from './availability'
  import BrowseFrame from './browse-frame.svelte'
  import { posterUrl } from './poster'
  import { titleHref } from './title-id'

  interface Props {
    client: Client<typeof LibraryService>
  }

  type Filter = 'all' | 'available' | 'missing' | 'partial'

  const { client }: Props = $props()

  let listed = $state.raw<readonly SeriesSummary[]>()
  let failure = $state<string>()
  let filter = $state<Filter>('all')

  const load = async () => {
    failure = undefined
    try {
      const response = await client.listSeries({})
      listed = response.series
    } catch (error) {
      failure = connectMessage(error)
    }
  }

  $effect(() => {
    void load()
  })

  const matching = (value: LibraryAvailability) => listed?.filter((series) => series.availability === value)
  const available = $derived(matching(LibraryAvailability.AVAILABLE))
  const partial = $derived(matching(LibraryAvailability.PARTIAL))
  const missing = $derived(matching(LibraryAvailability.MISSING))
  const shown = $derived({ all: listed, available, missing, partial }[filter])

  const caption = (series: SeriesSummary) =>
    [series.year > 0 ? String(series.year) : '', seriesStatusLabel(series.status)].filter(Boolean).join(' · ')
</script>

<svelte:head>
  <title>{m.library_page_title({ title: m.library_series() })}</title>
</svelte:head>

<BrowseFrame
  add={m.discover_add_series()}
  empty={
    filter === 'all'
      ? { text: m.library_series_empty_text(), title: m.library_no_series_yet() }
      : { text: m.library_no_series_matches(), title: m.library_no_series_here() }
  }
  {failure}
  filters={[
    { count: listed?.length, label: m.library_filter_all(), value: 'all' },
    { count: available?.length, label: m.library_availability_available(), value: 'available' },
    { count: partial?.length, label: m.library_availability_partial(), value: 'partial' },
    { count: missing?.length, label: m.library_availability_missing(), value: 'missing' },
  ]}
  loading={listed === undefined}
  onretry={load}
  shown={shown?.length ?? 0}
  title={m.library_series()}
  bind:filter
>
  {#each shown ?? [] as series (series.id)}
    {@const presentation = availability(series.availability)}
    <PosterCard
      badge={{ label: presentation.label, tone: presentation.badge }}
      href={titleHref(LibraryMediaKind.SERIES, series.tmdbId)}
      meta={caption(series)}
      src={posterUrl(series.posterPath)}
      title={series.title}
    >
      {#snippet icon()}
        {#if series.availability === LibraryAvailability.AVAILABLE}
          <Check />
        {:else if series.availability === LibraryAvailability.UPCOMING}
          <Clock />
        {:else}
          <Alert />
        {/if}
      {/snippet}
    </PosterCard>
  {/each}
</BrowseFrame>
