<script lang="ts">
  import DownloadClientsPanel from '@/features/download-clients/download-clients-panel.svelte'
  import { downloadClient, downloadQueue } from '@/lib/client/downloads-api'
</script>

<svelte:head><title>Download clients · Armadarr</title></svelte:head>

<DownloadClientsPanel clients={downloadClient} queue={downloadQueue} />
