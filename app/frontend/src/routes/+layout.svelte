<script lang="ts">
  import '@/styles/global.css'
  import { page } from '$app/state'

  import AppShell from '@/components/app-shell/app-shell.svelte'

  import type { LayoutProps } from './$types'

  const { children, data }: LayoutProps = $props()
</script>

<AppShell currentPath={page.url.pathname} surface={data.surface}>{@render children()}</AppShell>
