<script lang="ts">
  import { page } from '$app/state'
  import { createClient } from '@connectrpc/connect'
  import { createConnectTransport } from '@connectrpc/connect-web'

  import Indexers from '@/features/indexers/indexers.svelte'
  import { IndexerService } from '@/gen/armadarr/v1/indexers_pb'
  import { issueClient } from '@/lib/client/api'
  import { m } from '@/lib/paraglide/messages'

  const client = createClient(IndexerService, createConnectTransport({ baseUrl: '/api' }))
</script>

<svelte:head>
  <title>{m.nav_page_title({ name: m.nav_indexers() })}</title>
</svelte:head>

<Indexers {client} issues={issueClient} target={page.url.searchParams.get('focus') ?? undefined} />
