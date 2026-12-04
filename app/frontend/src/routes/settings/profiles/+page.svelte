<script lang="ts">
  import Profiles from '@/features/profiles/profiles.svelte'
  import { profileClient, profileSyncClient } from '@/lib/client/api'
</script>

<svelte:head><title>Profiles · Armadarr</title></svelte:head>

<Profiles profiles={profileClient} sync={profileSyncClient} />
