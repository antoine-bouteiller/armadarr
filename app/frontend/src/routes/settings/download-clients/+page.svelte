<script lang="ts">
  import DownloadClientsPanel from '@/features/download-clients/download-clients-panel.svelte'
  import { issueClient } from '@/lib/client/api'
  import { downloadClient, downloadQueue } from '@/lib/client/downloads-api'
  import { m } from '@/lib/paraglide/messages'
</script>

<svelte:head>
  <title>{m.nav_page_title({ name: m.nav_settings_download_clients() })}</title>
</svelte:head>

<DownloadClientsPanel clients={downloadClient} issues={issueClient} queue={downloadQueue} />
