<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'
  import Search from '@/components/ui/data-display/icons/search.svelte'
  import type { LibraryMediaFile, SeriesEpisode } from '@/gen/armadarr/v1/library_pb'
  import type { SubtitlesService } from '@/gen/armadarr/v1/subtitles_pb'
  import { m } from '@/lib/paraglide/messages'

  import { episodeCode, formatDate } from './format'
  import MediaFileCard from './media-file-card.svelte'

  interface Props {
    allowSubtitleActions: boolean
    episode: SeriesEpisode
    /** The file the episode is linked to, if it has one. */
    file?: LibraryMediaFile
    onreload: () => Promise<void>
    onSearch: () => void
    onToggle: () => void
    open: boolean
    season: number
    subtitles: Client<typeof SubtitlesService>
  }

  const { allowSubtitleActions, episode, file, onreload, onSearch, onToggle, open, season, subtitles }: Props = $props()

  const code = $derived(episodeCode(season, episode.number))
  const aired = $derived(episode.airedAt === undefined ? undefined : timestampDate(episode.airedAt))
  const state = $derived.by(() => {
    if (file !== undefined) {
      return file.quality
    }
    if (episode.missing) {
      return m.library_availability_missing()
    }
    if (episode.airedAt === undefined) {
      return m.library_no_air_date()
    }
    return aired !== undefined && aired.getTime() > Date.now() ? m.library_airs({ date: formatDate(episode.airedAt) }) : m.library_no_file()
  })
</script>

{#snippet cells()}
  <span class="code">{code}</span>
  <span class="name">
    {episode.title}
    {#if episode.airedAt !== undefined && aired !== undefined && aired.getTime() <= Date.now()}
      <span class="faint"> · {formatDate(episode.airedAt)}</span>
    {/if}
  </span>
  <span class={['state', { missing: file === undefined && episode.missing }]}>{state}</span>
{/snippet}

<li>
  <div class="head">
    {#if file === undefined}
      <div class="row">
        {@render cells()}
        <span class="chev"></span>
      </div>
    {:else}
      <button aria-expanded={open} class="row" onclick={onToggle} type="button">
        {@render cells()}
        <span class="chev"><ChevronRight size="sm" /></span>
      </button>
    {/if}
    {#if episode.id > 0}
      <Button
        aria-label={m.library_interactive_search_for({ name: code })}
        onclick={onSearch}
        size="icon"
        title={m.library_interactive_search_for({ name: code })}
        variant="ghost"
      >
        <Search />
      </Button>
    {/if}
  </div>
  {#if file !== undefined && open}
    <div class="detail"><MediaFileCard {allowSubtitleActions} client={subtitles} {file} {onreload} variant="inset" /></div>
  {/if}
</li>

<style>
  li {
    border-top: 1px solid var(--line);
  }

  .head {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    padding-right: var(--s-5);
  }

  .row {
    display: grid;
    grid-template-columns: 64px minmax(0, 1fr) auto 15px;
    gap: var(--s-3);
    align-items: center;
    width: 100%;
    min-height: 44px;
    padding: var(--s-2) var(--s-2) var(--s-2) calc(var(--s-5) + 15px + var(--s-3));
    text-align: left;
    font: var(--t-subhead);
    font-weight: 400;
  }

  button.row:hover {
    background: color-mix(in oklab, var(--surface-2) 60%, transparent);
  }

  .code {
    color: var(--text-muted);
    font: var(--t-footnote);
    font-family: var(--font-mono);
  }

  .faint {
    color: var(--text-faint);
  }

  .state {
    color: var(--text-muted);
    font: var(--t-footnote);
    text-align: right;
    white-space: nowrap;
  }

  .missing {
    color: var(--fail);
    font-weight: 600;
  }

  .chev {
    display: inline-flex;
    color: var(--text-faint);
    transition: transform var(--dur-fast) var(--ease-out);
  }

  [aria-expanded='true'] .chev {
    transform: rotate(90deg);
  }

  .detail {
    margin: var(--s-2) var(--s-5) var(--s-4) calc(var(--s-5) + 15px + var(--s-3));
  }

  @media (max-width: 640px) {
    .row {
      grid-template-areas:
        'code name chev'
        'code state chev';
      grid-template-columns: 56px minmax(0, 1fr) 15px;
      row-gap: 2px;
      padding-left: var(--s-5);
    }

    .code {
      grid-area: code;
      align-self: start;
      padding-top: 2px;
    }

    .name {
      grid-area: name;
    }

    .state {
      grid-area: state;
      text-align: left;
    }

    .chev {
      grid-area: chev;
    }

    .detail {
      margin: 0;
    }

    .detail > :global(.card) {
      border: 0;
      border-top: 1px solid var(--line);
      border-radius: 0;
    }
  }
</style>
