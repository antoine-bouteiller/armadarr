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
  import { m } from '@/lib/paraglide/messages'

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
      showToast(m.library_settings_root_folder_deleted({ path: target.path }))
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

<Panel title={m.library_settings_root_folders_title()}>
  {#snippet actions()}
    {#if roots === undefined || roots.length > 0}
      <Button onclick={() => (adding = true)} size="sm"><Add size="sm" />{m.library_settings_root_folder_add()}</Button>
    {/if}
  {/snippet}
  {#if failure !== undefined}
    <div class="notice">
      <Banner>
        <p><b>{m.library_settings_root_folders_failed()}</b></p>
        <p>{failure}</p>
      </Banner>
      <span class="retry"><Button onclick={onreload}>{m.library_settings_try_again()}</Button></span>
    </div>
  {:else if roots === undefined}
    <div aria-busy="true" class="notice"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else if roots.length === 0}
    <EmptyState title={m.library_settings_root_folders_empty_title()}>
      {#snippet icon()}<Film />{/snippet}
      {m.library_settings_root_folders_empty_text()}
      {#snippet action()}<Button onclick={() => (adding = true)} variant="primary"><Add size="sm" />{m.library_settings_root_folder_add()}</Button
        >{/snippet}
    </EmptyState>
  {:else}
    <p class="hint">{m.library_settings_root_folders_hint()}</p>
    <ul class="list">
      {#each roots as root (root.id)}
        <li class="row">
          <span class="icon">
            {#if root.mediaKind === LibraryMediaKind.MOVIE}<Film size="sm" />{:else}<Tv size="sm" />{/if}
          </span>
          <div class="identity">
            <p class="name">
              <b>{root.path}</b><Tag>{root.mediaKind === LibraryMediaKind.MOVIE ? m.library_settings_movies() : m.library_settings_series()}</Tag>
            </p>
            <p class="detail">{titles(root.mediaKind, count(root))}</p>
          </div>
          <Button aria-label={m.library_settings_root_folder_delete_aria({ path: root.path })} onclick={() => ask(root)} size="sm"
            ><Trash size="sm" />{m.common_delete()}</Button
          >
        </li>
      {/each}
    </ul>
  {/if}
</Panel>

{#if adding}
  <AddRootDialog onadded={onreload} onclose={() => (adding = false)} {settings} />
{/if}

<Dialog
  bind:open={confirming}
  closeButton={false}
  title={target === undefined
    ? m.library_settings_root_folder_delete_title_fallback()
    : m.library_settings_root_folder_delete_title({ path: target.path })}
>
  {#if target !== undefined}
    <p class="note">
      {#if count(target) === 0}
        {m.library_settings_root_folder_delete_note_empty()}
      {:else if target.mediaKind === LibraryMediaKind.MOVIE}
        {m.library_settings_root_folder_delete_note_movies({ count: count(target) })}
      {:else}
        {m.library_settings_root_folder_delete_note_series({ count: count(target) })}
      {/if}
    </p>
  {/if}
  {#if deleteFailure}<p class="failure" role="alert">{deleteFailure}</p>{/if}
  {#snippet footer()}
    <Button onclick={() => (confirming = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={deleting} onclick={remove} variant="danger">{m.library_settings_root_folder_delete_confirm()}</Button>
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
