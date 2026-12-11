<script lang="ts">
  import '@/styles/global.css'
  import { page } from '$app/state'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import { PendingRequests, setPendingRequests } from '@/features/requests/pending-requests.svelte'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { requestAdminClient } from '@/lib/client/api'

  import type { LayoutProps } from './$types'

  const { children, data }: LayoutProps = $props()

  const pending = new PendingRequests(requestAdminClient)
  setPendingRequests(pending)

  $effect(() => {
    if (data.surface === Surface.PRIVATE) {
      void pending.load()
    }
  })
</script>

<AppShell counts={{ '/requests': pending.count }} currentPath={page.url.pathname} surface={data.surface}>{@render children()}</AppShell>
