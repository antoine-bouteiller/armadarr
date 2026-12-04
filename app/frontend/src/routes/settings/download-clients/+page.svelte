<script lang="ts">
  import DownloadClientsPanel from '@/features/download-clients/download-clients-panel.svelte'
  import { issueClient } from '@/lib/client/api'
  import { downloadClient, downloadQueue } from '@/lib/client/downloads-api'
</script>

<svelte:head><title>Download clients · Armadarr</title></svelte:head>

<DownloadClientsPanel clients={downloadClient} issues={issueClient} queue={downloadQueue} />
