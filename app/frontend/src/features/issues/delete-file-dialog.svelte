<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'

  interface Props {
    onclose: () => void
    /** Resolves to the failure message, or nothing once the file was deleted. */
    onconfirm: () => Promise<string | undefined>
    path: string
  }

  const { onclose, onconfirm, path }: Props = $props()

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

<Dialog bind:open title="Delete file?">
  <p class="text">The file is deleted from disk. This can't be undone.</p>
  <p class="path">{path}</p>
  {#if error !== undefined}<p class="error" role="alert">{error}</p>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">Cancel</Button>
    <Button disabled={busy} onclick={confirm} variant="danger">Delete file</Button>
  {/snippet}
</Dialog>

<style>
  .text {
    color: var(--text-muted);
  }

  .path {
    margin-top: var(--s-3);
    font-family: var(--font-mono);
    overflow-wrap: anywhere;
  }

  .error {
    margin-top: var(--s-3);
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }
</style>
