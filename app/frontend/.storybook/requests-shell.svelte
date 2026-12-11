<script lang="ts">
  import { untrack } from 'svelte'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import { PendingRequests } from '@/features/requests/pending-requests.svelte'
  import Requests from '@/features/requests/requests.svelte'
  import { Surface } from '@/gen/armadarr/v1/session_pb'

  import type { stubRequestList } from './request-list-stub'

  interface Props {
    stub: ReturnType<typeof stubRequestList>
    surface: Surface
  }

  const { stub, surface }: Props = $props()

  // The root layout's wiring: the private shell reads the pending count, and the page keeps it current.
  const pending = new PendingRequests(untrack(() => stub.admin))

  $effect(() => {
    if (surface === Surface.PRIVATE) {
      void pending.load()
    }
  })
</script>

<AppShell counts={{ '/requests': pending.count }} currentPath="/requests" search={stub.requests} {surface}>
  <Requests
    admin={stub.admin}
    oncount={(count) => (pending.count = count)}
    profiles={stub.profiles}
    requests={stub.requests}
    settings={stub.settings}
    {surface}
  />
</AppShell>
