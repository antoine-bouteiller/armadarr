<script lang="ts">
  import Downloads from '@/features/downloads/downloads.svelte'
  import { downloadClient, downloadQueue } from '@/lib/client/downloads-api'
</script>

<Downloads {downloadClient} {downloadQueue} />
