<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'
  import Search from '@/components/ui/data-display/icons/search.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import type { LibraryMediaFile, SeriesEpisode, SeriesSeason } from '@/gen/armadarr/v1/library_pb'
  import type { SubtitlesService } from '@/gen/armadarr/v1/subtitles_pb'
  import { m } from '@/lib/paraglide/messages'

  import { availability } from './availability'
  import EpisodeRow from './episode-row.svelte'
  import { formatDate, seasonName } from './format'

  interface Props {
    canManageSubtitles: (fileId: number) => boolean
    files: ReadonlyMap<number, LibraryMediaFile>
    /** The episodes whose file card is expanded, as `<season>/<episode>`. */
    openEpisodes: ReadonlySet<string>
    onToggleEpisode: (key: string) => void
    onToggleSeason: () => void
    onreload: () => Promise<void>
    onRemove: () => void
    onSearch: () => void
    onSearchEpisode: (episode: SeriesEpisode) => void
    open: boolean
    /** The preview of this season's removal is being read. */
    previewing: boolean
    /** A request waits for this season, which the catalog has not selected yet. */
    requested?: boolean
    season: SeriesSeason
    subtitles: Client<typeof SubtitlesService>
  }

  const {
    canManageSubtitles,
    files,
    onreload,
    onRemove,
    onSearch,
    onSearchEpisode,
    onToggleEpisode,
    onToggleSeason,
    open,
    openEpisodes,
    previewing,
    requested = false,
    season,
    subtitles,
  }: Props = $props()

  const name = $derived(seasonName(season.number))
  const withFile = $derived(season.episodes.filter((episode) => files.has(episode.fileId)).length)
  const missing = $derived(season.episodes.filter((episode) => episode.missing).length)
  const next = $derived(
    season.episodes.find((episode) => episode.airedAt !== undefined && timestampDate(episode.airedAt).getTime() > Date.now())?.airedAt
  )
  const summary = $derived(
    season.episodes.length === 0
      ? m.library_no_episodes_announced()
      : [
          m.library_season_progress({ episodes: m.library_episode_count({ count: season.episodes.length }), withFile }),
          missing > 0 ? m.library_season_missing({ count: missing }) : '',
          next === undefined ? '' : m.library_season_next({ date: formatDate(next) }),
        ]
          .filter((part) => part !== '')
          .join(' · ')
  )
  const presentation = $derived(availability(season.availability))
</script>

<div class="season">
  <div class="head">
    <button aria-expanded={open} class="toggle" disabled={season.episodes.length === 0} onclick={onToggleSeason} type="button">
      <span class="chev"><ChevronRight size="sm" /></span>
      <span>
        <b>{name}</b>
        <small>{summary}</small>
      </span>
    </button>
    <div class="state">
      {#if season.selected}
        <Status label={presentation.label} tone={presentation.tone} />
        <Button aria-label={m.library_remove_named({ name })} disabled={previewing} onclick={onRemove} size="sm" variant="ghost">
          {m.common_remove()}
        </Button>
      {:else if requested}
        <Status label={m.title_requested()} tone="info" />
      {:else}
        <span class="faint">{m.library_not_wanted()}</span>
      {/if}
    </div>
    <Button
      aria-label={m.library_interactive_search_for({ name })}
      onclick={onSearch}
      size="icon"
      title={m.library_interactive_search_for({ name })}
      variant="ghost"
    >
      <Search />
    </Button>
  </div>
  {#if open}
    <ul class="episodes">
      {#each season.episodes as episode (episode.number)}
        {@const key = `${season.number}/${episode.number}`}
        <EpisodeRow
          allowSubtitleActions={canManageSubtitles(episode.fileId)}
          {episode}
          file={files.get(episode.fileId)}
          {onreload}
          onSearch={() => onSearchEpisode(episode)}
          onToggle={() => onToggleEpisode(key)}
          open={openEpisodes.has(key)}
          season={season.number}
          {subtitles}
        />
      {/each}
    </ul>
  {/if}
</div>

<style>
  .season {
    border-top: 1px solid var(--line);
  }

  .head {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto;
    align-items: center;
    gap: var(--s-2);
    padding-right: var(--s-5);
  }

  .toggle {
    display: flex;
    align-items: center;
    gap: var(--s-3);
    width: 100%;
    min-height: 60px;
    padding: var(--s-2) 0 var(--s-2) var(--s-5);
    border-radius: 0;
    text-align: left;
  }

  .toggle:disabled {
    cursor: default;
    opacity: 1;
  }

  .toggle:not(:disabled):hover b {
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  b {
    display: block;
    font: var(--t-subhead);
    font-weight: 600;
  }

  small {
    display: block;
    margin-top: 2px;
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .chev {
    display: inline-flex;
    color: var(--text-faint);
    transition: transform var(--dur-fast) var(--ease-out);
  }

  .toggle:disabled .chev {
    visibility: hidden;
  }

  [aria-expanded='true'] .chev {
    transform: rotate(90deg);
  }

  .state {
    display: flex;
    align-items: center;
    gap: var(--s-2);
  }

  .faint {
    color: var(--text-faint);
    font: var(--t-footnote);
  }

  @media (max-width: 640px) {
    .head {
      grid-template-columns: minmax(0, 1fr) auto;
      row-gap: 0;
    }

    .toggle {
      min-height: 52px;
    }

    .state {
      grid-row: 2;
      grid-column: 1 / -1;
      padding: 0 0 var(--s-3) calc(var(--s-5) + 15px + var(--s-3));
    }
  }
</style>
