<script lang="ts">
  import { page } from '$app/state'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'

  const notFound = $derived(page.status === 404)
</script>

<svelte:head><title>{notFound ? 'Not found' : 'Error'} · Armadarr</title></svelte:head>

<EmptyState size="lg" title={notFound ? 'Page not found' : 'Something went wrong'}>
  {#snippet icon()}<Alert size="xl" />{/snippet}
  {notFound ? `Nothing lives at ${page.url.pathname}.` : page.error?.message}
  {#snippet action()}<Button href="/">Go to Today</Button>{/snippet}
</EmptyState>
