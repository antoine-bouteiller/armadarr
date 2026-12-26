<script lang="ts">
  import type { NavItem } from '@/components/navigation/nav-items'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import { m } from '@/lib/paraglide/messages'

  const { item }: { item: NavItem } = $props()
</script>

<svelte:head>
  <title>{m.nav_page_title({ name: item.label })}</title>
</svelte:head>

<EmptyState size="lg" title={item.label}>
  {#snippet icon()}<item.icon size="xl" />{/snippet}
  {m.shell_not_built()}
</EmptyState>
