<script lang="ts">
  import SubtitleProviders from '@/features/subtitle-providers/subtitle-providers.svelte'
  import SubtitleTranslation from '@/features/subtitle-translation/subtitle-translation.svelte'
  import { subtitleProvidersClient, subtitleTranslationClient } from '@/lib/client/api'
  import { m } from '@/lib/paraglide/messages'
</script>

<svelte:head><title>{m.nav_page_title({ name: m.nav_subtitles() })}</title></svelte:head>

<div class="stack">
  <SubtitleProviders client={subtitleProvidersClient} />
  <SubtitleTranslation client={subtitleTranslationClient} />
</div>

<style>
  .stack {
    display: grid;
    gap: var(--s-5);
  }
</style>
