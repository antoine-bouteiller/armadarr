<script lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import Checkbox from '@/components/ui/forms/checkbox/checkbox.svelte'
  import type { DownloadActivityService } from '@/gen/armadarr/v1/download_activity_pb'
  import type { Issue, IssueService } from '@/gen/armadarr/v1/issues_pb'
  import type { LibraryService, LibrarySettingsService } from '@/gen/armadarr/v1/library_pb'
  import type { ProfileService } from '@/gen/armadarr/v1/profiles_pb'
  import { libraryClient } from '@/lib/client/api'
  import { downloadActivityClient } from '@/lib/client/downloads-api'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import { isDeletableFile } from './delete-file'
  import DeleteFileDialog from './delete-file-dialog.svelte'
  import { downloadIssue } from './download-activity'
  import type { DownloadIssue } from './download-activity'
  import DownloadActivityDialog from './download-activity-dialog.svelte'
  import IssueDisplay from './issue-display.svelte'
  import { isMatchable } from './match-folder'
  import MatchFolderDialog from './match-folder-dialog.svelte'

  interface Props {
    client: Client<typeof IssueService>
    activity?: Client<typeof DownloadActivityService>
    /** What Delete file calls. Without it, no issue offers Delete file. */
    files?: Client<typeof LibraryService>
    /** What Match folder reads and writes. Without it, an unmatched folder offers no Match folder. */
    matching?: {
      library: Client<typeof LibraryService>
      profiles: Client<typeof ProfileService>
      settings: Client<typeof LibrarySettingsService>
    }
    /** The id of the issue to mark and scroll to. */
    target?: string
  }

  const { client, activity = downloadActivityClient, files, matching, target }: Props = $props()

  let listed = $state.raw<readonly Issue[]>()
  let listFailure = $state<string>()
  let showDismissed = $state(false)
  let busy = $state(false)
  let rowFailure = $state.raw<{ id: number; message: string }>()
  let matched = $state.raw<Issue>()
  let deleting = $state.raw<Issue>()
  let downloadAction = $state.raw<DownloadIssue>()
  let staleDecision = $state(false)

  let latest = 0
  // An older retry must not undo a later dismissal on screen.
  const load = async () => {
    latest += 1
    const mine = latest
    try {
      const response = await client.listIssues({ includeDismissed: true })
      if (mine === latest) {
        listed = response.issues
        listFailure = undefined
      }
    } catch (error) {
      if (mine === latest) {
        listFailure = connectMessage(error)
      }
    }
  }

  $effect(() => {
    void load()
  })

  const refreshStale = () => {
    staleDecision = true
    listed = undefined
    void load()
  }

  // Only opening a dismissed target overrides the operator's filter.
  let openedTarget: string | undefined = undefined
  $effect(() => {
    if (listed === undefined || openedTarget === target) {
      return
    }
    openedTarget = target
    if (listed.find((issue) => String(issue.id) === target)?.dismissedAt !== undefined) {
      showDismissed = true
    }
  })

  const visible = $derived(listed?.filter((issue) => showDismissed || issue.dismissedAt === undefined))

  const change = async (issue: Issue, send: () => Promise<unknown>) => {
    busy = true
    rowFailure = undefined
    try {
      await send()
      await load()
    } catch (error) {
      if (ConnectError.from(error).code === Code.NotFound) {
        await load()
      } else {
        rowFailure = { id: issue.id, message: connectMessage(error) }
      }
    } finally {
      busy = false
    }
  }

  const dismiss = (issue: Issue) => change(issue, () => client.dismissIssue({ id: issue.id }))
  const restore = (issue: Issue) => change(issue, () => client.restoreIssue({ id: issue.id }))

  const deleteFile = async (library: Client<typeof LibraryService>, issue: Issue) => {
    try {
      await library.deleteIssueFile({ issueId: issue.id })
    } catch (error) {
      if (ConnectError.from(error).code !== Code.NotFound) {
        return connectMessage(error)
      }
    }
    deleting = undefined
    await load()
    return undefined
  }

  const scrollTo = (row: HTMLElement, marked: boolean) => {
    if (marked) {
      row.scrollIntoView({ block: 'center' })
    }
  }
</script>

<svelte:head><title>{m.issues_title()}</title></svelte:head>

<div class="page">
  <header class="head">
    <div>
      <h1>{m.issues_heading()}</h1>
    </div>
    <label class="filter"><Checkbox bind:checked={showDismissed} />{m.issues_show_dismissed()}</label>
  </header>

  {#if staleDecision}
    <Banner><p>{m.issues_stale_decision()}</p></Banner>
  {/if}

  {#if listFailure !== undefined}
    <div class="failure">
      <Banner>
        <p><b>{m.issues_list_failed()}</b></p>
        <p>{listFailure}</p>
      </Banner>
      <span class="retry"><Button onclick={load}>{m.issues_try_again()}</Button></span>
    </div>
  {:else if visible === undefined}
    <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else if visible.length === 0}
    <div class="panel">
      <EmptyState title={m.issues_empty()}>
        {#snippet icon()}<Check />{/snippet}
      </EmptyState>
    </div>
  {:else}
    <ul class="panel list">
      {#each visible as issue (issue.id)}
        {@const marked = String(issue.id) === target}
        {@const action = issue.dismissedAt === undefined ? downloadIssue(issue) : undefined}
        <li aria-current={marked ? 'location' : undefined} class={['item', { marked }]} {@attach (row) => scrollTo(row, marked)}>
          <IssueDisplay error={rowFailure?.id === issue.id ? rowFailure.message : undefined} here="/issues" {issue} variant="row">
            {#snippet actions()}
              {#if action !== undefined}
                <Button
                  disabled={busy}
                  onclick={() => {
                    staleDecision = false
                    downloadAction = action
                  }}
                  size="sm"
                >
                  {action.kind === 'ambiguous_download' ? m.issues_confirm_coverage() : m.issues_resolve_removal()}
                </Button>
              {/if}
              {#if matching !== undefined && isMatchable(issue)}
                <Button disabled={busy} onclick={() => (matched = issue)} size="sm">{m.issues_match_folder()}</Button>
              {/if}
              {#if files !== undefined && isDeletableFile(issue)}
                <Button disabled={busy} onclick={() => (deleting = issue)} size="sm">{m.issues_delete_file()}</Button>
              {/if}
              {#if issue.dismissedAt === undefined}
                <Button disabled={busy} onclick={() => dismiss(issue)} size="sm">{m.issues_dismiss()}</Button>
              {:else}
                <Button disabled={busy} onclick={() => restore(issue)} size="sm">{m.issues_restore()}</Button>
              {/if}
            {/snippet}
          </IssueDisplay>
        </li>
      {/each}
    </ul>
  {/if}
</div>

{#if matching !== undefined && matched !== undefined}
  <MatchFolderDialog
    issue={matched}
    library={matching.library}
    onclose={() => (matched = undefined)}
    onmatched={load}
    profiles={matching.profiles}
    settings={matching.settings}
  />
{/if}

{#if files !== undefined && deleting !== undefined}
  {@const issue = deleting}
  <DeleteFileDialog onclose={() => (deleting = undefined)} onconfirm={() => deleteFile(files, issue)} path={issue.subject} />
{/if}

{#if downloadAction !== undefined}
  <DownloadActivityDialog
    action={downloadAction}
    {activity}
    library={matching?.library ?? files ?? libraryClient}
    onclose={() => (downloadAction = undefined)}
    onresolved={load}
    onstale={refreshStale}
  />
{/if}

<style>
  .page {
    display: grid;
    gap: var(--s-5);
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-4);
    justify-content: space-between;
  }

  h1 {
    font: var(--t-title1);
    letter-spacing: var(--t-title1-track);
  }

  .filter {
    display: inline-flex;
    align-items: center;
    gap: var(--s-2);
    color: var(--text-muted);
    font: var(--t-subhead);
    cursor: pointer;
  }

  .panel {
    border: 1px solid var(--line);
    border-radius: var(--r-panel);
    background: var(--surface-1);
  }

  .item {
    padding: var(--s-4) var(--s-5);
  }

  .item:not(:first-child) {
    border-top: 1px solid var(--line);
  }

  .marked {
    background: var(--accent-soft);
  }

  .failure,
  .loading {
    display: grid;
    gap: var(--s-3);
  }

  .retry {
    justify-self: start;
  }

  @media (max-width: 860px) {
    h1 {
      font: var(--t-title2);
      letter-spacing: var(--t-title2-track);
    }
  }
</style>
