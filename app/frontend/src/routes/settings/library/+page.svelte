<script lang="ts">
  import LibrarySettings from '@/features/library-settings/library-settings.svelte'
  import { issueClient, librarySettingsClient, profileClient, taskClient } from '@/lib/client/api'
</script>

<svelte:head><title>Library · Armadarr</title></svelte:head>

<LibrarySettings issues={issueClient} profiles={profileClient} settings={librarySettingsClient} tasks={taskClient} />
