<script lang="ts">
  import type { Snippet } from 'svelte'

  const { children, title }: { children: Snippet; title: string } = $props()
  const id = $props.id()
</script>

<section aria-labelledby={id} class="section">
  <h2 class="heading" {id}>{title}</h2>
  {@render children()}
</section>

<style>
  .section {
    display: grid;
    gap: 16px;
    padding-bottom: 32px;
    border-bottom: 1px solid var(--line);
  }

  .section:last-child {
    padding-bottom: 0;
    border-bottom: 0;
  }

  .heading {
    font: var(--t-title3);
    letter-spacing: var(--t-title3-track);
  }
</style>
