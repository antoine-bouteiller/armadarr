<script lang="ts">
  import Tasks from '@/features/tasks/tasks.svelte'
  import { taskClient } from '@/lib/client/api'
  import { m } from '@/lib/paraglide/messages'
</script>

<svelte:head>
  <title>{m.nav_page_title({ name: m.nav_settings_tasks() })}</title>
</svelte:head>

<Tasks client={taskClient} />
