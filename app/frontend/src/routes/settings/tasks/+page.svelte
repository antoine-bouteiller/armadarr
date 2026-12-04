<script lang="ts">
  import Tasks from '@/features/tasks/tasks.svelte'
  import { taskClient } from '@/lib/client/api'
</script>

<svelte:head><title>Tasks · Armadarr</title></svelte:head>

<Tasks client={taskClient} />
