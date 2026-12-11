<script lang="ts">
  import { page } from '$app/state'

  import NotFound from '@/components/app-shell/not-found.svelte'
  import { startLink } from '@/components/navigation/surface-routes'
  import Button from '@/components/ui/actions/button/button.svelte'
  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { m } from '@/lib/paraglide/messages'

  const notFound = $derived(page.status === 404)
  // The root load may be what failed, so there may be no session.
  const surface = $derived((page.data['surface'] as Surface | undefined) ?? Surface.UNSPECIFIED)
  const start = $derived(startLink(surface))
</script>

<svelte:head
  >{#if !notFound}<title>{m.nav_page_title({ name: m.routes_error() })}</title>{/if}</svelte:head
>

{#if notFound}
  <NotFound pathname={page.url.pathname} {surface} />
{:else}
  <EmptyState size="lg" title={m.routes_error_title()}>
    {#snippet icon()}<Alert size="xl" />{/snippet}
    {page.error?.message}
    {#snippet action()}<Button href={start.href}>{start.label}</Button>{/snippet}
  </EmptyState>
{/if}
