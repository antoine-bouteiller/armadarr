<script lang="ts">
  import { startLink } from '@/components/navigation/surface-routes'
  import Button from '@/components/ui/actions/button/button.svelte'
  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import type { Surface } from '@/gen/armadarr/v1/session_pb'
  import { m } from '@/lib/paraglide/messages'

  const { pathname, surface }: { pathname: string; surface: Surface } = $props()

  const start = $derived(startLink(surface))
</script>

<svelte:head>
  <title>{m.nav_page_title({ name: m.shell_not_found() })}</title>
</svelte:head>

<EmptyState size="lg" title={m.shell_not_found_title()}>
  {#snippet icon()}<Alert size="xl" />{/snippet}
  {m.shell_not_found_body({ pathname })}
  {#snippet action()}<Button href={start.href}>{start.label}</Button>{/snippet}
</EmptyState>
