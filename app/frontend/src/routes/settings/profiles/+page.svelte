<script lang="ts">
  import Profiles from '@/features/profiles/profiles.svelte'
  import { profileClient, profileSyncClient } from '@/lib/client/api'
  import { m } from '@/lib/paraglide/messages'
</script>

<svelte:head>
  <title>{m.nav_page_title({ name: m.nav_settings_profiles() })}</title>
</svelte:head>

<Profiles profiles={profileClient} sync={profileSyncClient} />
