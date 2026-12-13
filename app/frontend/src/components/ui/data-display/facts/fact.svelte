<script lang="ts">
  import type { Snippet } from 'svelte'

  interface FactProps {
    children: Snippet
    href?: string
    label: string
  }

  const { children, href, label }: FactProps = $props()
</script>

<div>
  <dt>
    {#if href === undefined}{label}{:else}<a {href}>{label}</a>{/if}
  </dt>
  <dd>{@render children()}</dd>
</div>

<style>
  dt {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  a:hover {
    text-decoration: underline;
  }

  dd {
    margin-top: 2px;
    font: var(--t-title3);
    letter-spacing: var(--t-title3-track);
  }
</style>
