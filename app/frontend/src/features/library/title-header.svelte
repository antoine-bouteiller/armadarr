<script lang="ts">
  import type { ComponentProps, Snippet } from 'svelte'

  import Status from '@/components/ui/data-display/status/status.svelte'
  import type { TitleRating } from '@/gen/armadarr/v1/library_pb'
  import { m } from '@/lib/paraglide/messages'

  import { posterUrl } from './poster'
  import TmdbRating from './tmdb-rating.svelte'

  interface Props {
    actions: Snippet
    /** The age rating, shown before the facts. */
    certification?: string
    /** Controls at the top right, beside the title. */
    corner?: Snippet
    /** The people behind the title, each with their jobs. */
    crew?: readonly { jobs: string; name: string }[]
    /** Short facts about the title, shown in a row after its name. */
    facts: readonly string[]
    heading?: HTMLHeadingElement
    /** The name of the original language, or empty when unknown. */
    language: string
    overview: string
    posterPath: string
    /** Unset when TMDB has no votes for the title. */
    rating: Pick<TitleRating, 'score' | 'votes'> | undefined
    /** What the library holds of the title, or that a request waits. Unset otherwise. */
    status?: { label: string; tone: ComponentProps<typeof Status>['tone'] }
    tagline?: string
    title: string
  }

  let {
    actions,
    certification = '',
    corner,
    crew = [],
    facts,
    heading = $bindable(),
    language,
    overview,
    posterPath,
    rating,
    status,
    tagline = '',
    title,
  }: Props = $props()

  const src = $derived(posterUrl(posterPath))
  let failed = $state(false)

  let overviewElement = $state<HTMLParagraphElement | null>(null)
  let overviewWidth = $state(0)
  let overviewOpen = $state(false)
  // Only phones clamp the overview, so the toggle shows only where text is cut.
  const clamped = $derived.by(() => {
    void overviewWidth
    void overview
    return overviewElement !== null && overviewElement.scrollHeight > overviewElement.clientHeight
  })
</script>

<header class="head">
  <div class="poster">
    {#if src === undefined || failed}
      <span aria-hidden="true" class="fallback">{title}</span>
    {:else}
      <img alt={m.library_poster_alt({ title })} onerror={() => (failed = true)} {src} />
    {/if}
  </div>
  <div class="intro">
    <div class="title">
      <h1 bind:this={heading} tabindex="-1">{title}</h1>
      {@render corner?.()}
    </div>
    <div class="meta">
      <p class="facts">
        {#if certification !== ''}<span class="fact"><span class="cert">{certification}</span></span>{/if}
        {#each facts as fact, index (index)}<span class="fact">{fact}</span>{/each}
        {#if language !== ''}<span class="fact"><span class="prefix">{m.library_original_language_prefix()}</span> {language}</span>{/if}
      </p>
      <p class={['signals', { after: certification !== '' || facts.length > 0 || language !== '' }]}>
        {#if rating !== undefined}<TmdbRating {rating} />{/if}
        {#if rating !== undefined && status !== undefined}<span aria-hidden="true" class="dot">·</span>{/if}
        {#if status !== undefined}<Status label={status.label} tone={status.tone} />{/if}
      </p>
    </div>
  </div>
  <div class="body">
    {#if tagline !== ''}<p class="tagline">{tagline}</p>{/if}
    {#if overview !== ''}
      <p bind:this={overviewElement} class={['overview', { open: overviewOpen }]} bind:clientWidth={overviewWidth}>{overview}</p>
      {#if clamped || overviewOpen}
        <button class="more" onclick={() => (overviewOpen = !overviewOpen)} type="button">{overviewOpen ? m.library_less() : m.library_more()}</button
        >
      {/if}
    {/if}
    {#if crew.length > 0}
      <dl class="crew">
        {#each crew as member}
          <div>
            <dt>{member.jobs}</dt>
            <dd>{member.name}</dd>
          </div>
        {/each}
      </dl>
    {/if}
    <div class="actions">{@render actions()}</div>
  </div>
</header>

<style>
  .head {
    display: grid;
    grid-template-areas:
      'poster intro'
      'poster body';
    grid-template-rows: auto 1fr;
    grid-template-columns: 180px minmax(0, 1fr);
    gap: 0 var(--s-6);
    align-items: start;
  }

  .intro {
    grid-area: intro;
  }

  .body {
    grid-area: body;
    margin-top: var(--s-4);
  }

  .poster {
    grid-area: poster;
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

  .title {
    display: flex;
    align-items: flex-start;
    gap: var(--s-3);
  }

  h1 {
    flex: 1;
    min-width: 0;
    font: var(--t-title1);
    letter-spacing: var(--t-title1-track);
    overflow-wrap: anywhere;
  }

  .meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2) var(--s-3);
    margin-top: var(--s-2);
    color: var(--text-muted);
    font: var(--t-subhead);
  }

  .facts,
  .signals {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2) var(--s-3);
  }

  /* Each separator sits in the gap before its fact, so the one starting a wrapped line falls outside and is clipped. */
  .facts {
    column-gap: calc(var(--s-3) * 2);
    overflow: hidden;
  }

  .fact {
    position: relative;
  }

  .fact::before {
    content: '·';
    position: absolute;
    left: calc(-1 * var(--s-3));
    color: var(--text-faint);
    transform: translateX(-50%);
  }

  .after::before {
    content: '·';
    color: var(--text-faint);
  }

  .dot {
    color: var(--text-faint);
  }

  .cert {
    padding: 0 5px;
    border: 1px solid var(--line-strong);
    border-radius: 4px;
    font: var(--t-caption);
  }

  .tagline {
    margin-bottom: var(--s-2);
    color: var(--text-muted);
    font-style: italic;
  }

  .overview {
    max-width: 68ch;
  }

  .crew {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
    gap: var(--s-3) var(--s-5);
    max-width: 68ch;
    margin-top: var(--s-4);
  }

  .crew dt {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .crew dd {
    font: var(--t-subhead);
    font-weight: 600;
  }

  .more {
    margin-top: var(--s-1);
    color: var(--accent-text);
    font: var(--t-subhead);
    font-weight: 600;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s-2);
  }

  .actions:has(:global(> *)) {
    margin-top: var(--s-5);
  }

  @media (max-width: 640px) {
    .head {
      grid-template-areas:
        'poster intro'
        'body body';
      grid-template-rows: auto;
      grid-template-columns: 110px minmax(0, 1fr);
      gap: 0 var(--s-4);
    }

    .body {
      margin-top: var(--s-4);
    }

    .meta {
      flex-direction: column;
      align-items: flex-start;
    }

    .after::before {
      content: none;
    }

    .prefix {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }

    .crew {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: var(--s-3) var(--s-4);
    }

    .crew dt,
    .crew dd {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    .actions :global(.primary) {
      display: flex;
      flex: 1;
    }

    .actions :global(.primary > .button) {
      flex: 1;
    }

    .actions :global(.secondary) {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }

    .overview:not(.open) {
      display: -webkit-box;
      overflow: hidden;
      -webkit-box-orient: vertical;
      -webkit-line-clamp: 3;
      line-clamp: 3;
    }

    h1 {
      font: var(--t-title2);
      letter-spacing: var(--t-title2-track);
    }
  }
</style>
