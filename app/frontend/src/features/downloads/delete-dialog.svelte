<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import CheckRow from '@/components/ui/forms/check-row/check-row.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'

  import ErrorText from './error-text.svelte'
  import { plural } from './format'

  interface Props {
    count: number
    /** Why the confirmation can no longer be sent. It disables Delete. */
    invalid?: string
    onclose: () => void
    /** Resolves to the failure message, or nothing once the request succeeded. */
    onconfirm: (deleteFiles: boolean) => Promise<string | undefined>
  }

  const { count, invalid, onclose, onconfirm }: Props = $props()

  let open = $state(true)
  let deleteFiles = $state(false)
  let busy = $state(false)
  let error = $state<string>()

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const confirm = async () => {
    busy = true
    error = await onconfirm(deleteFiles)
    busy = false
  }
</script>

<Dialog bind:open title="Delete {plural(count, 'torrent')}?">
  <p class="text">{count === 1 ? 'It is' : 'They are'} removed from the download client. Nothing is blocklisted.</p>
  <CheckRow bind:checked={deleteFiles} description="Downloaded data is removed from disk. This can't be undone." title="Also delete files" />
  {#if invalid}<ErrorText>{invalid}</ErrorText>{/if}
  {#if error && error !== invalid}<ErrorText>{error}</ErrorText>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">Cancel</Button>
    <Button disabled={busy || invalid !== undefined} onclick={confirm} variant="danger">Delete</Button>
  {/snippet}
</Dialog>

<style>
  .text {
    color: var(--text-muted);
  }
</style>
