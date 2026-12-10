<script lang="ts">
  import { page } from '$app/state'

  import Downloads from '@/features/downloads/downloads.svelte'
  import { issueClient } from '@/lib/client/api'
  import { downloadClient, downloadQueue } from '@/lib/client/downloads-api'
</script>

<Downloads {downloadClient} {downloadQueue} issues={issueClient} target={page.url.searchParams.get('focus') ?? undefined} />
