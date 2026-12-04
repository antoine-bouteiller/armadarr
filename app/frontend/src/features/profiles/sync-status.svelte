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
      return { label: current.queued ? 'Syncing · 1 more queued' : 'Syncing', tone: 'info' } as const
    }
    if (current.state === TaskState.PENDING) {
      return { label: 'Waiting', tone: 'idle' } as const
    }
    if (failed) {
      return { label: 'Download failed', tone: 'fail' } as const
    }
    return current.finishedAt === undefined ? ({ label: 'Not synced yet', tone: 'idle' } as const) : ({ label: 'Synced', tone: 'ok' } as const)
  }

  const nextSync = (current: Task) => {
    if (current.state === TaskState.RUNNING) {
      return 'Running'
    }
    if (current.state === TaskState.PENDING) {
      return 'Waiting'
    }
    if (current.nextAt === undefined) {
      return '—'
    }
    const remaining = timestampDate(current.nextAt).getTime() - now
    return remaining <= 0 ? 'Due now' : `${failed ? 'Retry in' : 'In'} ${until(remaining)}`
  }

  const commitUrl = (commit: string) => `https://github.com/TRaSH-Guides/Guides/commit/${commit}`
</script>

<Panel title="TRaSH guide">
  {#snippet actions()}
    {#if task !== undefined}
      {@const state = stateOf(task)}
      <Status label={state.label} tone={state.tone} />
    {/if}
    <Button disabled={syncing || task?.queued === true || task?.state === TaskState.PENDING} onclick={onsync} size="sm">
      <Play size="sm" />Sync now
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
        <dt>Last sync</dt>
        <dd>
          {#if task.finishedAt === undefined}
            Never
          {:else}
            {failed ? 'Failed ' : ''}<time datetime={timestampDate(task.finishedAt).toISOString()}>{ago(timestampDate(task.finishedAt), now)}</time>
          {/if}
        </dd>
      </div>
      <div>
        <dt>Guide commit</dt>
        <dd>
          {#if status.guideCommit === ''}
            <span class="none">None yet</span>
          {:else}
            <a class="mono" href={commitUrl(status.guideCommit)} rel="noreferrer" target="_blank">{status.guideCommit.slice(0, 7)}</a>
          {/if}
        </dd>
      </div>
      <div>
        <dt>Next sync</dt>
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
