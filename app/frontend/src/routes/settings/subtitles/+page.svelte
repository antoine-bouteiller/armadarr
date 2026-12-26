<script lang="ts">
  import { page } from '$app/state'

  import SubtitleProviders from '@/features/subtitle-providers/subtitle-providers.svelte'
  import SubtitleTranslation from '@/features/subtitle-translation/subtitle-translation.svelte'
  import { issueClient, subtitleProvidersClient, subtitleTranslationClient } from '@/lib/client/api'
  import { m } from '@/lib/paraglide/messages'

  const target = $derived(page.url.searchParams.get('focus') ?? undefined)
</script>

<svelte:head>
  <title>{m.nav_page_title({ name: m.nav_subtitles() })}</title>
</svelte:head>

<div class="stack">
  <SubtitleProviders client={subtitleProvidersClient} issues={issueClient} {target} />
  <SubtitleTranslation client={subtitleTranslationClient} issues={issueClient} {target} />
</div>

<style>
  .stack {
    display: grid;
    gap: var(--s-5);
  }
</style>
