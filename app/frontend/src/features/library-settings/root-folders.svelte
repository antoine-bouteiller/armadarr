<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Add from '@/components/ui/data-display/icons/add.svelte'
  import Film from '@/components/ui/data-display/icons/film.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import Tv from '@/components/ui/data-display/icons/tv.svelte'
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import { connectMessage } from '@/features/issues/connect-message'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import type { LibrarySettingsService, RootFolder } from '@/gen/armadarr/v1/library_pb'

  import AddRootDialog from './add-root-dialog.svelte'
  import { titles } from './titles'

  interface Props {
    /** Why the root folders could not be listed. */
    failure?: string
    onreload: () => void
    /** The registered root folders, or none while they load. */
    roots?: readonly RootFolder[]
    settings: Client<typeof LibrarySettingsService>
  }

  const { failure, onreload, roots, settings }: Props = $props()

  let adding = $state(false)
  let confirming = $state(false)
  let target = $state.raw<RootFolder>()
  let deleteFailure = $state<string>()
  let deleting = $state(false)

  const ask = (root: RootFolder) => {
    target = root
    deleteFailure = undefined
    confirming = true
  }

  const remove = async () => {
    if (target === undefined) {
      return
    }
    deleting = true
    deleteFailure = undefined
    try {
      await settings.deleteRootFolder({ id: target.id })
      showToast(`Deleted ${target.path}`)
      onreload()
      confirming = false
    } catch (error) {
      deleteFailure = connectMessage(error)
    } finally {
      deleting = false
    }
  }

  const count = (root: RootFolder) => Number(root.titleCount)
</script>

<Panel title="Root folders">
  {#snippet actions()}
    {#if roots === undefined || roots.length > 0}
      <Button onclick={() => (adding = true)} size="sm"><Add size="sm" />Add root folder</Button>
    {/if}
  {/snippet}
  {#if failure !== undefined}
    <div class="notice">
      <Banner>
        <p><b>Root folders could not be listed.</b></p>
        <p>{failure}</p>
      </Banner>
      <span class="retry"><Button onclick={onreload}>Try again</Button></span>
    </div>
  {:else if roots === undefined}
    <div aria-busy="true" class="notice"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else if roots.length === 0}
    <EmptyState title="No root folder">
      {#snippet icon()}<Film />{/snippet}
      Every folder inside a root folder is a title. Add the folders your movies and series live in.
      {#snippet action()}<Button onclick={() => (adding = true)} variant="primary"><Add size="sm" />Add root folder</Button>{/snippet}
    </EmptyState>
  {:else}
    <p class="hint">Every folder inside is a title. Folders named with a TMDB, TVDB or IMDb id are added on the next scan.</p>
    <ul class="list">
      {#each roots as root (root.id)}
        <li class="row">
          <span class="icon">
            {#if root.mediaKind === LibraryMediaKind.MOVIE}<Film size="sm" />{:else}<Tv size="sm" />{/if}
          </span>
          <div class="identity">
            <p class="name">
              <b>{root.path}</b><Tag>{root.mediaKind === LibraryMediaKind.MOVIE ? 'Movies' : 'Series'}</Tag>
            </p>
            <p class="detail">{titles(root.mediaKind, count(root))}</p>
          </div>
          <Button aria-label="Delete {root.path}" onclick={() => ask(root)} size="sm"><Trash size="sm" />Delete</Button>
        </li>
      {/each}
    </ul>
  {/if}
</Panel>

{#if adding}
  <AddRootDialog onadded={onreload} onclose={() => (adding = false)} {settings} />
{/if}

<Dialog bind:open={confirming} closeButton={false} title="Delete {target?.path ?? 'root folder'}?">
  {#if target !== undefined}
    <p class="note">
      {count(target) === 0 ? 'No title is in it.' : `Its ${titles(target.mediaKind, count(target))} leave the library.`}
      Nothing is deleted from disk.
    </p>
  {/if}
  {#if deleteFailure}<p class="failure" role="alert">{deleteFailure}</p>{/if}
  {#snippet footer()}
    <Button onclick={() => (confirming = false)} variant="ghost">Cancel</Button>
    <Button disabled={deleting} onclick={remove} variant="danger">Delete root folder</Button>
  {/snippet}
</Dialog>

<style>
  .notice {
    display: grid;
    gap: var(--s-3);
    padding: var(--s-5);
  }

  .retry {
    justify-self: start;
  }

  .hint {
    padding: var(--s-4) var(--s-5) 0;
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .list {
    container-type: inline-size;
  }

  .row {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s-3) var(--s-4);
    padding: var(--s-4) var(--s-5);
  }

  .row:not(:first-child) {
    border-top: 1px solid var(--line);
  }

  .icon {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: 9px;
    background: var(--idle-soft);
    color: var(--idle);
  }

  .name {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2);
  }

  b {
    font: var(--t-subhead);
    font-family: var(--font-mono);
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .detail {
    margin-top: 2px;
    color: var(--text-muted);
  }

  .note {
    color: var(--text-muted);
    font: var(--t-footnote);
    letter-spacing: var(--t-footnote-track);
  }

  .failure {
    color: var(--fail);
    font: var(--t-footnote);
    letter-spacing: var(--t-footnote-track);
    overflow-wrap: anywhere;
  }
</style>
