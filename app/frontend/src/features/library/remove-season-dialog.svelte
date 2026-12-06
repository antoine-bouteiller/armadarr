<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'

  import { plural } from './format'

  interface Props {
    /** Said above the list when the files changed after the operator last saw it. */
    notice?: string
    onclose: () => void
    onconfirm: () => Promise<void>
    /** Every path the server will delete. */
    paths: readonly string[]
    /** Another season shares a video in `paths`. */
    sharedVideo: boolean
    /** The season, such as "Season 2". */
    season: string
    title: string
  }

  const { notice, onclose, onconfirm, paths, season, sharedVideo, title }: Props = $props()

  let open = $state(true)
  let busy = $state(false)

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const confirm = async () => {
    busy = true
    await onconfirm()
    busy = false
  }
</script>

<Dialog bind:open title="Remove {season} from {title}?">
  <div class="content">
    <p class="text">
      {#if paths.length > 0}
        This deletes {plural(paths.length, 'file')} from disk and stops automatic grabs for this season.
      {:else}
        This stops automatic grabs for this season. There are no files to delete.
      {/if}
    </p>
    {#if notice !== undefined}<Banner><p>{notice}</p></Banner>{/if}
    {#if sharedVideo}
      <Banner><p>A video listed here is shared with another season. That season's episodes lose access to it.</p></Banner>
    {/if}
    {#if paths.length > 0}
      <ul aria-label="Files to delete" class="files">
        {#each paths as path (path)}<li>{path}</li>{/each}
      </ul>
    {/if}
  </div>
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">Cancel</Button>
    <Button disabled={busy} onclick={confirm} variant="danger">Remove season</Button>
  {/snippet}
</Dialog>

<style>
  .content {
    display: grid;
    gap: var(--s-3);
  }

  .text {
    color: var(--text-muted);
  }

  .files {
    display: grid;
    gap: var(--s-2);
    max-height: min(240px, 34dvh);
    padding: var(--s-3);
    overflow: auto;
    border-radius: var(--r-btn);
    background: var(--surface-2);
    font-family: var(--font-mono);
    font-size: 12px;
    overflow-wrap: anywhere;
  }
</style>
