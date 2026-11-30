<script lang="ts">
  import type { Snippet } from 'svelte'

  interface PosterCardProps {
    badge?: { label: string; tone: 'fail' | 'info' | 'ok' | 'wait' }
    href: string
    icon?: Snippet
    meta?: string
    src?: string
    title: string
  }

  const { badge, href, icon, meta, src, title }: PosterCardProps = $props()

  let loaded = $state(false)
  let failed = $state(false)
</script>

<a class="poster" {href}>
  <span class="art">
    {#if badge}
      <span aria-label={badge.label} class={['badge', badge.tone]} role="img">{@render icon?.()}</span>
    {/if}
    {#if src === undefined || failed}
      <span aria-hidden="true" class="fallback">{title}</span>
    {:else}
      <img class={{ loaded }} alt="" onerror={() => (failed = true)} onload={() => (loaded = true)} {src} />
    {/if}
  </span>
  <span class="name">{title}</span>
  {#if meta !== undefined}
    <span class="meta">{meta}</span>
  {/if}
</a>

<style>
  .poster {
    display: grid;
    gap: var(--s-2);
    align-content: start;
    color: inherit;
  }

  .art {
    position: relative;
    aspect-ratio: var(--poster-ratio);
    border-radius: var(--r-card);
    overflow: hidden;
    background: var(--surface-2);
    box-shadow: 0 0 0 1px var(--line);
    transition:
      transform var(--dur) var(--ease-out),
      box-shadow var(--dur) var(--ease-out);
  }

  .poster:hover .art {
    transform: translateY(-3px);
    box-shadow: var(--shadow-lift);
  }

  img {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
    opacity: 0;
    transition: opacity var(--dur-slow) var(--ease-out);
  }

  img.loaded {
    opacity: 1;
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

  .name {
    font: var(--t-subhead);
    font-weight: 600;
  }

  .meta {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .badge {
    --owner-icon-size: 13px;
    --owner-icon-stroke: 2.4;
    position: absolute;
    top: 8px;
    right: 8px;
    z-index: 1;
    display: grid;
    place-items: center;
    width: 24px;
    height: 24px;
    border-radius: 50%;
    color: #fff;
    box-shadow: 0 0 0 2px rgb(0 0 0 / 25%);
  }

  .ok {
    background: var(--ok);
  }

  .info {
    background: var(--info);
  }

  .fail {
    background: var(--fail);
  }

  .wait {
    background: var(--wait);
    color: #2a1a00;
  }
</style>
