<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import { m } from '@/lib/paraglide/messages'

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

<Dialog bind:open title={m.downloads_delete_title({ count })}>
  <p class="text">{m.downloads_delete_warning()}</p>
  {#if invalid}<ErrorText>{invalid}</ErrorText>{/if}
  {#if error && error !== invalid}<ErrorText>{error}</ErrorText>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={busy || invalid !== undefined} onclick={confirm} variant="danger">
      {m.downloads_delete_confirm({ count })}
    </Button>
  {/snippet}
</Dialog>

<style>
  .text {
    color: var(--text-muted);
  }
</style>
