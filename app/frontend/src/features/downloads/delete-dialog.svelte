<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'

  import ErrorText from './error-text.svelte'
  import { plural } from './format'

  interface Props {
    count: number
    /** Why the confirmation can no longer be sent. It disables Delete. */
    invalid?: string
    onclose: () => void
    /** Resolves to the failure message, or nothing once the request succeeded. */
    onconfirm: () => Promise<string | undefined>
  }

  const { count, invalid, onclose, onconfirm }: Props = $props()

  let open = $state(true)
  let busy = $state(false)
  let error = $state<string>()

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const confirm = async () => {
    busy = true
    error = await onconfirm()
    busy = false
  }
</script>

<Dialog bind:open title="Delete {plural(count, 'torrent')} and {count === 1 ? 'its' : 'their'} files?">
  <p class="text">The downloaded files will be permanently deleted from disk. This also blocklists linked releases for their movie or series.</p>
  {#if invalid}<ErrorText>{invalid}</ErrorText>{/if}
  {#if error && error !== invalid}<ErrorText>{error}</ErrorText>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">Cancel</Button>
    <Button disabled={busy || invalid !== undefined} onclick={confirm} variant="danger">
      Delete {count === 1 ? 'torrent' : 'torrents'} and files
    </Button>
  {/snippet}
</Dialog>

<style>
  .text {
    color: var(--text-muted);
  }
</style>
