<script lang="ts">
  import type { ComponentProps, Snippet } from 'svelte'

  import Status from '@/components/ui/data-display/status/status.svelte'
  import type { TitleRating } from '@/gen/armadarr/v1/library_pb'

  import { posterUrl } from './poster'
  import TmdbRating from './tmdb-rating.svelte'

  interface Props {
    actions: Snippet
    /** Short facts about the title, shown in a row after its name. */
    facts: readonly string[]
    folder: string
    overview: string
    posterPath: string
    /** Unset when TMDB has no votes for the title. */
    rating: TitleRating | undefined
    /** What the library holds of the title. */
    status: { label: string; tone: ComponentProps<typeof Status>['tone'] }
    title: string
  }

  const { actions, facts, folder, overview, posterPath, rating, status, title }: Props = $props()

  const src = $derived(posterUrl(posterPath))
  let failed = $state(false)
</script>

<header class="head">
  <div class="poster">
    {#if src === undefined || failed}
      <span aria-hidden="true" class="fallback">{title}</span>
    {:else}
      <img alt="Poster of {title}" onerror={() => (failed = true)} {src} />
    {/if}
  </div>
  <div class="text">
    <h1>{title}</h1>
    <p class="facts">
      {#each facts as fact, index (index)}<span>{fact}</span><span aria-hidden="true" class="dot">·</span>{/each}
      {#if rating !== undefined}<TmdbRating {rating} /><span aria-hidden="true" class="dot">·</span>{/if}
      <Status label={status.label} tone={status.tone} />
    </p>
    <p class="folder">{folder}</p>
    {#if overview !== ''}<p class="overview">{overview}</p>{/if}
    <div class="actions">{@render actions()}</div>
  </div>
</header>

<style>
  .head {
    display: grid;
    grid-template-columns: 180px minmax(0, 1fr);
    gap: var(--s-6);
    align-items: start;
  }

  .poster {
    position: relative;
    aspect-ratio: var(--poster-ratio);
    overflow: hidden;
    border-radius: var(--r-card);
    background: var(--surface-2);
    box-shadow: 0 0 0 1px var(--line);
  }

  img {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .fallback {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: flex-end;
    padding: var(--s-3);
    color: var(--text-muted);
    font: 600 15px / 1.2 var(--font-display);
  }

  h1 {
    font: var(--t-title1);
    letter-spacing: var(--t-title1-track);
    overflow-wrap: anywhere;
  }

  .facts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2) var(--s-3);
    margin-top: var(--s-2);
    color: var(--text-muted);
    font: var(--t-subhead);
  }

  .folder {
    margin-top: var(--s-2);
    color: var(--text-muted);
    font: var(--t-footnote);
    font-family: var(--font-mono);
    overflow-wrap: anywhere;
  }

  .dot {
    color: var(--text-faint);
  }

  .overview {
    max-width: 68ch;
    margin-top: var(--s-4);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s-2);
    margin-top: var(--s-5);
  }

  @media (max-width: 640px) {
    .head {
      grid-template-columns: 110px minmax(0, 1fr);
      gap: var(--s-4);
    }

    h1 {
      font: var(--t-title2);
      letter-spacing: var(--t-title2-track);
    }
  }
</style>
