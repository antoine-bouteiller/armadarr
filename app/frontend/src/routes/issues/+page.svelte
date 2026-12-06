<script lang="ts">
  import { page } from '$app/state'

  import Issues from '@/features/issues/issues.svelte'
  import { issueClient, libraryClient, librarySettingsClient, profileClient } from '@/lib/client/api'
</script>

<Issues
  client={issueClient}
  files={libraryClient}
  matching={{ library: libraryClient, profiles: profileClient, settings: librarySettingsClient }}
  target={page.url.hash.slice(1)}
/>
