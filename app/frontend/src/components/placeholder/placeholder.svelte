<script lang="ts">
  import type { NavItem } from '@/components/navigation/nav-items'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'

  const { item }: { item: NavItem } = $props()
</script>

<svelte:head><title>{item.label} · Armadarr</title></svelte:head>

<EmptyState size="lg" title={item.label}>
  {#snippet icon()}<item.icon size="xl" />{/snippet}
  Not built yet.
</EmptyState>
