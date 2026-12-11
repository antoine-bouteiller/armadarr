<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'
  import Film from '@/components/ui/data-display/icons/film.svelte'
  import Tv from '@/components/ui/data-display/icons/tv.svelte'
  import { posterUrl, profileUrl } from '@/features/library/poster'
  import { SearchKind } from '@/gen/armadarr/v1/requests_pb'
  import type { SearchRow } from '@/gen/armadarr/v1/requests_pb'
  import { m } from '@/lib/paraglide/messages'

  import { groupRows, initials, rowCaption, rowHref, rowKey } from './search-rows'
  import type { SearchSession } from './search-session.svelte'

  interface Props {
    active?: string
    id?: string
    onback: () => void
    onperson: (row: SearchRow) => void
    onretry?: () => void
    /** A title row was activated. The row is a link, so its click still navigates. */
    ontitle?: (row: SearchRow) => void
    session: SearchSession
    variant: 'dropdown' | 'page'
  }

  const { active, id, onback, onperson, onretry, ontitle, session, variant }: Props = $props()

  const dropdown = $derived(variant === 'dropdown')

  const titles = $derived(session.person === undefined ? undefined : session.titles)
  const rows = $derived(session.person === undefined ? session.rows : titles?.titles)
  const failure = $derived(session.person === undefined ? session.failure : session.titlesFailure)
  const pending = $derived(failure === undefined && rows === undefined)
  const blank = $derived(session.person === undefined && session.text.trim() === '')

  const summary = $derived.by(() => {
    if (titles !== undefined) {
      return m.search_person_titles({ count: titles.titles.length, name: titles.name })
    }
    if (pending) {
      return m.search_searching()
    }
    return rows === undefined || blank || failure !== undefined ? '' : m.search_results_count({ count: rows.length })
  })

  const retry = () => {
    onretry?.()
    if (session.person === undefined) {
      session.retry()
    } else {
      void session.showPerson(session.person)
    }
  }

  let panel: HTMLElement | undefined = $state()
  let back: HTMLButtonElement | undefined = $state()

  const rowElement = (key: string) => panel?.querySelector<HTMLElement>(`[data-key="${key}"]`) ?? undefined

  export const rowElements = () => [...(panel?.querySelectorAll<HTMLElement>('.row') ?? [])]

  export const focusRow = (key: string) => {
    const row = rowElement(key)
    row?.focus({ preventScroll: true })
    return row !== undefined
  }

  export const focusBack = () => back?.focus({ preventScroll: true })

  export const scroll = (top?: number) => {
    if (panel === undefined) {
      return 0
    }
    if (top !== undefined) {
      panel.scrollTop = top
    }
    return panel.scrollTop
  }

  // The thumbnail's image sits over its icon, and goes when it cannot load.
  const broken = $state<Record<string, boolean>>({})
</script>

{#snippet thumb(row: SearchRow)}
  {@const key = rowKey(row)}
  {#if row.kind === SearchKind.PERSON}
    <span aria-hidden="true" class="thumb person">
      {initials(row.name)}
      {#if row.imagePath !== '' && !broken[key]}
        <img alt="" loading="lazy" onerror={() => (broken[key] = true)} src={profileUrl(row.imagePath)} />
      {/if}
    </span>
  {:else}
    <span aria-hidden="true" class="thumb">
      {#if row.kind === SearchKind.MOVIE}<Film size="sm" />{:else}<Tv size="sm" />{/if}
      {#if row.imagePath !== '' && !broken[key]}
        <img alt="" loading="lazy" onerror={() => (broken[key] = true)} src={posterUrl(row.imagePath)} />
      {/if}
    </span>
  {/if}
{/snippet}

{#snippet body(row: SearchRow)}
  {@render thumb(row)}
  <span class="caption">
    <b>{row.name}</b>
    <small>{rowCaption(row)}</small>
  </span>
  <span class="chevron"><ChevronRight size="sm" /></span>
{/snippet}

<section aria-label={m.search_results()} bind:this={panel} class={['results', variant]}>
  <div class="summary">
    {#if session.person !== undefined}
      <button bind:this={back} class="back" onclick={onback} type="button"><ChevronRight size="sm" />{m.title_back_to_results()}</button>
    {/if}
    <span role="status">{summary}</span>
  </div>
  {#if failure !== undefined}
    <div class="failure">
      <p role="alert">{session.person === undefined ? m.search_failed() : m.search_person_failed()} {failure}</p>
      <Button onclick={retry} size="sm">{m.search_try_again()}</Button>
    </div>
  {:else if rows !== undefined && rows.length === 0}
    <p class="hint">{blank ? m.search_hint_idle() : m.search_hint_none()}</p>
  {/if}
  <div aria-label={dropdown ? m.search_results() : undefined} {id} role={dropdown ? 'listbox' : undefined}>
    {#each groupRows(rows ?? []) as group (group.key)}
      {@const headingId = `${id ?? 'search'}-${group.key}`}
      <section aria-labelledby={headingId} class="group" role={dropdown ? 'group' : undefined}>
        <h2 id={headingId}>{group.heading}</h2>
        <ul role={dropdown ? 'presentation' : undefined}>
          {#each group.rows as row (rowKey(row))}
            {@const key = rowKey(row)}
            {@const href = rowHref(row)}
            {@const option = dropdown ? { 'aria-selected': active === key, id: `${id}-${key}`, role: 'option', tabindex: -1 } : {}}
            <li role={dropdown ? 'presentation' : undefined}>
              {#if href === undefined}
                <button {...option} class="row" data-key={key} onclick={() => onperson(row)} type="button">{@render body(row)}</button>
              {:else}
                <a {...option} class="row" data-key={key} {href} onclick={() => ontitle?.(row)}>{@render body(row)}</a>
              {/if}
            </li>
          {/each}
        </ul>
      </section>
    {/each}
  </div>
</section>

<style>
  .results {
    overflow-y: auto;
    overscroll-behavior: contain;
  }

  .dropdown {
    position: absolute;
    inset: calc(100% + var(--s-2)) 0 auto;
    z-index: var(--z-topbar);
    max-height: min(480px, 65dvh);
    padding: var(--s-2);
    border: 1px solid var(--line-strong);
    border-radius: var(--r-panel);
    background: var(--surface-1);
    box-shadow: var(--shadow-modal);
  }

  .page {
    flex: 1;
    min-height: 0;
    padding: var(--s-3) var(--gutter);
  }

  .summary {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s-3);
    padding: var(--s-2);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .page .summary {
    min-height: 44px;
  }

  .back {
    display: inline-flex;
    align-items: center;
    gap: var(--s-1);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .back:hover {
    color: var(--text);
  }

  .back :global(svg) {
    transform: rotate(180deg);
  }

  .group + .group {
    margin-top: var(--s-2);
    padding-top: var(--s-2);
    border-top: 1px solid var(--line);
  }

  h2 {
    padding: var(--s-2);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .page h2 {
    color: var(--text);
    font: var(--t-title3);
  }

  .row {
    display: flex;
    align-items: center;
    gap: var(--s-3);
    width: 100%;
    min-height: 48px;
    padding: var(--s-2);
    border-radius: var(--r-btn);
    text-align: left;
  }

  .page .row {
    min-height: 58px;
  }

  .row:hover,
  .row[aria-selected='true'],
  .row:focus-visible {
    background: var(--surface-2);
  }

  .thumb {
    position: relative;
    display: grid;
    flex: none;
    place-items: center;
    width: 32px;
    height: 40px;
    overflow: hidden;
    border-radius: var(--r-sm);
    background: var(--surface-3);
    color: var(--text-muted);
  }

  .thumb img {
    position: absolute;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .person {
    height: 32px;
    border-radius: 50%;
    background: var(--accent-soft);
    color: var(--accent-text);
    font: var(--t-caption);
  }

  .caption {
    display: grid;
    flex: 1;
    gap: 2px;
    min-width: 0;
  }

  .caption b {
    overflow: hidden;
    font: var(--t-subhead);
    font-weight: 600;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .caption small {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .chevron {
    display: grid;
    flex: none;
    color: var(--text-faint);
  }

  .hint,
  .failure {
    padding: var(--s-2);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .failure {
    display: grid;
    justify-items: start;
    gap: var(--s-3);
    color: var(--fail);
    overflow-wrap: anywhere;
  }
</style>
