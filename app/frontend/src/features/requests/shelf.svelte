<script lang="ts">
  import type { Snippet } from 'svelte'

  interface Props {
    children: Snippet
    heading: string
    /** The shelf holds portraits, which are narrower than posters. */
    people?: boolean
  }

  const { children, heading, people = false }: Props = $props()

  const headingId = $props.id()
</script>

<section aria-labelledby={headingId}>
  <h2 id={headingId}>{heading}</h2>
  <div class={['shelf', { people }]}>{@render children()}</div>
</section>

<style>
  h2 {
    margin: var(--s-4) 0;
    font: var(--t-title2);
    letter-spacing: var(--t-title2-track);
  }

  .shelf {
    display: grid;
    grid-auto-flow: column;
    grid-auto-columns: 156px;
    gap: var(--s-4);
    overflow-x: auto;
    padding-bottom: var(--s-2);
    scroll-snap-type: x mandatory;
  }

  .shelf > :global(*) {
    scroll-snap-align: start;
  }

  .people {
    grid-auto-columns: 112px;
  }
</style>
