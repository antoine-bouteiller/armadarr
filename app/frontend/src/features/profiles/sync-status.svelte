<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Play from '@/components/ui/data-display/icons/play.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { ago } from '@/features/issues/age'
  import IssueDisplay from '@/features/issues/issue-display.svelte'
  import { until } from '@/features/tasks/format'
  import type { GetSyncStatusResponse } from '@/gen/armadarr/v1/profiles_pb'
  import { TaskState } from '@/gen/armadarr/v1/tasks_pb'
  import type { Task } from '@/gen/armadarr/v1/tasks_pb'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    /** Why the last Sync now or status read failed. */
    error?: string
    /** When the status was read. */
    now: number
    onsync: () => void
    status?: GetSyncStatusResponse
    /** A Sync now request is on its way. */
    syncing: boolean
  }

  const { error, now, onsync, status, syncing }: Props = $props()

  const task = $derived(status?.task)
  const failed = $derived(task !== undefined && (task.failure !== undefined || task.failures > 0))

  const stateOf = (current: Task) => {
    if (current.state === TaskState.RUNNING) {
      return { label: current.queued ? m.profiles_sync_state_syncing_queued() : m.profiles_sync_state_syncing(), tone: 'info' } as const
    }
    if (current.state === TaskState.PENDING) {
      return { label: m.profiles_sync_waiting(), tone: 'idle' } as const
    }
    if (failed) {
      return { label: m.profiles_sync_state_download_failed(), tone: 'fail' } as const
    }
    return current.finishedAt === undefined
      ? ({ label: m.profiles_sync_state_never(), tone: 'idle' } as const)
      : ({ label: m.profiles_sync_state_synced(), tone: 'ok' } as const)
  }

  const nextSync = (current: Task) => {
    if (current.state === TaskState.RUNNING) {
      return m.profiles_sync_next_running()
    }
    if (current.state === TaskState.PENDING) {
      return m.profiles_sync_waiting()
    }
    if (current.nextAt === undefined) {
      return '—'
    }
    const remaining = timestampDate(current.nextAt).getTime() - now
    if (remaining <= 0) {
      return m.profiles_sync_next_due()
    }
    return failed ? m.profiles_sync_next_retry({ duration: until(remaining) }) : m.profiles_sync_next_in({ duration: until(remaining) })
  }

  const commitUrl = (commit: string) => `https://github.com/TRaSH-Guides/Guides/commit/${commit}`
</script>

<Panel title={m.profiles_sync_title()}>
  {#snippet actions()}
    {#if task !== undefined}
      {@const state = stateOf(task)}
      <Status label={state.label} tone={state.tone} />
    {/if}
    <Button disabled={syncing || task?.queued === true || task?.state === TaskState.PENDING} onclick={onsync} size="sm">
      <Play size="sm" />{m.profiles_sync_now()}
    </Button>
  {/snippet}
  {#if error !== undefined}
    <div class="notice">
      <Banner><p>{error}</p></Banner>
    </div>
  {/if}
  {#if task !== undefined && status !== undefined}
    <dl class="facts">
      <div>
        <dt>{m.profiles_sync_last()}</dt>
        <dd>
          {#if task.finishedAt === undefined}
            {m.profiles_sync_never()}
          {:else}
            {failed ? `${m.profiles_sync_failed()} ` : ''}<time datetime={timestampDate(task.finishedAt).toISOString()}
              >{ago(timestampDate(task.finishedAt), now)}</time
            >
          {/if}
        </dd>
      </div>
      <div>
        <dt>{m.profiles_sync_commit()}</dt>
        <dd>
          {#if status.guideCommit === ''}
            <span class="none">{m.profiles_sync_commit_none()}</span>
          {:else}
            <a class="mono" href={commitUrl(status.guideCommit)} rel="noreferrer" target="_blank">{status.guideCommit.slice(0, 7)}</a>
          {/if}
        </dd>
      </div>
      <div>
        <dt>{m.profiles_sync_next()}</dt>
        <dd>{nextSync(task)}</dd>
      </div>
    </dl>
    {#if task.failure !== undefined}
      <div class="failure"><IssueDisplay here="/settings/profiles" issue={task.failure} /></div>
    {/if}
  {/if}
</Panel>

<style>
  .notice,
  .failure {
    padding: 0 var(--s-5) var(--s-4);
  }

  .facts {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: var(--s-4);
    padding: var(--s-4) var(--s-5);
  }

  dt {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  dd {
    margin-top: 2px;
    font: var(--t-subhead);
    font-weight: 600;
  }

  a {
    color: var(--accent-text);
  }

  .mono {
    font-family: var(--font-mono);
  }

  .none {
    color: var(--text-faint);
    font-weight: 400;
  }

  @media (max-width: 640px) {
    .facts {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
