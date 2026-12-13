<script lang="ts">
  import Home from '@/features/home/home.svelte'
  import { getPendingRequests } from '@/features/requests/pending-requests.svelte'
  import { issueClient, libraryClient, requestAdminClient, systemClient } from '@/lib/client/api'
  import { downloadQueue } from '@/lib/client/downloads-api'

  const pending = getPendingRequests()
</script>

<Home
  {downloadQueue}
  issues={issueClient}
  library={libraryClient}
  requests={requestAdminClient}
  system={systemClient}
  oncount={(count) => (pending.count = count)}
/>
