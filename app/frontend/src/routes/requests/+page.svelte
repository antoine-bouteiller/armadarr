<script lang="ts">
  import { getPendingRequests } from '@/features/requests/pending-requests.svelte'
  import Requests from '@/features/requests/requests.svelte'
  import { librarySettingsClient, profileClient, requestAdminClient, requestClient } from '@/lib/client/api'

  import type { PageProps } from './$types'

  const { data }: PageProps = $props()

  const pending = getPendingRequests()
</script>

<Requests
  admin={requestAdminClient}
  oncount={(count) => (pending.count = count)}
  profiles={profileClient}
  requests={requestClient}
  settings={librarySettingsClient}
  surface={data.surface}
/>
