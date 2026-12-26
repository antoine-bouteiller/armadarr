<script lang="ts">
  import LibrarySettings from '@/features/library-settings/library-settings.svelte'
  import { issueClient, librarySettingsClient, profileClient, taskClient } from '@/lib/client/api'
  import { m } from '@/lib/paraglide/messages'
</script>

<svelte:head>
  <title>{m.nav_page_title({ name: m.nav_settings_library() })}</title>
</svelte:head>

<LibrarySettings issues={issueClient} profiles={profileClient} settings={librarySettingsClient} tasks={taskClient} />
