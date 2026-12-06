<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'

  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'
  import type { LibraryMediaFile, SeriesEpisode } from '@/gen/armadarr/v1/library_pb'

  import { episodeCode, formatDate } from './format'
  import MediaFileCard from './media-file-card.svelte'

  interface Props {
    episode: SeriesEpisode
    /** The file the episode is linked to, if it has one. */
    file?: LibraryMediaFile
    onToggle: () => void
    open: boolean
    season: number
  }

  const { episode, file, onToggle, open, season }: Props = $props()

  const code = $derived(episodeCode(season, episode.number))
  const aired = $derived(episode.airedAt === undefined ? undefined : timestampDate(episode.airedAt))
  const state = $derived.by(() => {
    if (file !== undefined) {
      return file.quality
    }
    if (episode.missing) {
      return 'Missing'
    }
    if (episode.airedAt === undefined) {
      return 'No air date'
    }
    return aired !== undefined && aired.getTime() > Date.now() ? `Airs ${formatDate(episode.airedAt)}` : 'No file'
  })
</script>

{#snippet cells()}
  <span class="code">{code}</span>
  <span>
    {episode.title}
    {#if episode.airedAt !== undefined && aired !== undefined && aired.getTime() <= Date.now()}
      <span class="faint"> · {formatDate(episode.airedAt)}</span>
    {/if}
  </span>
  <span class={['state', { missing: file === undefined && episode.missing }]}>{state}</span>
{/snippet}

<li>
  {#if file === undefined}
    <div class="row">
      {@render cells()}
      <span></span>
    </div>
  {:else}
    <button aria-expanded={open} class="row" onclick={onToggle} type="button">
      {@render cells()}
      <span class="chev"><ChevronRight size="sm" /></span>
    </button>
    {#if open}
      <div class="detail"><MediaFileCard {file} variant="inset" /></div>
    {/if}
  {/if}
</li>

<style>
  li {
    border-top: 1px solid var(--line);
  }

  .row {
    display: grid;
    grid-template-columns: 64px minmax(0, 1fr) auto 15px;
    gap: var(--s-3);
    align-items: center;
    width: 100%;
    min-height: 44px;
    padding: var(--s-2) var(--s-5) var(--s-2) calc(var(--s-5) + 15px + var(--s-3));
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
      grid-template-columns: 56px minmax(0, 1fr) auto 15px;
      padding-left: var(--s-5);
    }

    .detail {
      margin-left: var(--s-5);
    }
  }
</style>
