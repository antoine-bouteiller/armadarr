<script lang="ts">
  import { startLink } from '@/components/navigation/surface-routes'
  import Button from '@/components/ui/actions/button/button.svelte'
  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import type { Surface } from '@/gen/armadarr/v1/session_pb'

  const { pathname, surface }: { pathname: string; surface: Surface } = $props()

  const start = $derived(startLink(surface))
</script>

<svelte:head><title>Not found · Armadarr</title></svelte:head>

<EmptyState size="lg" title="Page not found">
  {#snippet icon()}<Alert size="xl" />{/snippet}
  Nothing lives at {pathname}.
  {#snippet action()}<Button href={start.href}>{start.label}</Button>{/snippet}
</EmptyState>
