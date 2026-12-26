<script lang="ts">
  import PlexSettings from '@/features/plex/plex-settings.svelte'
  import { plexClient } from '@/lib/client/api'
  import { m } from '@/lib/paraglide/messages'
</script>

<svelte:head>
  <title>{m.nav_page_title({ name: m.nav_settings_plex() })}</title>
</svelte:head>

<PlexSettings client={plexClient} />
