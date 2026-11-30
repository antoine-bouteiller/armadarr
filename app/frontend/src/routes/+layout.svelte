<script lang="ts">
  import '@/styles/global.css'
  import { page } from '$app/state'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import { healthClient } from '@/lib/client/api'

  import type { LayoutProps } from './$types'

  const { children }: LayoutProps = $props()
</script>

<AppShell currentPath={page.url.pathname} health={healthClient}>{@render children()}</AppShell>
