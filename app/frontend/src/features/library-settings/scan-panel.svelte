<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import Play from '@/components/ui/data-display/icons/play.svelte'
  import Search from '@/components/ui/data-display/icons/search.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { ago } from '@/features/issues/age'
  import { connectMessage } from '@/features/issues/connect-message'
  import IssueDisplay from '@/features/issues/issue-display.svelte'
  import { sourceLabel } from '@/features/issues/source-label'
  import { took, until } from '@/features/tasks/format'
  import type { Issue, IssueService } from '@/gen/armadarr/v1/issues_pb'
  import { TaskState } from '@/gen/armadarr/v1/tasks_pb'
  import type { Task, TaskService } from '@/gen/armadarr/v1/tasks_pb'
  import { m } from '@/lib/paraglide/messages'

  const scan = 'library.scan'
  const refreshMs = 5000

  interface Props {
    issues: Client<typeof IssueService>
    tasks: Client<typeof TaskService>
  }

  const { issues, tasks }: Props = $props()

  let listed = $state.raw<readonly Task[]>()
  let taskFailure = $state<string>()
  let open = $state.raw<readonly Issue[]>()
  let issueFailure = $state<string>()
  let now = $state(Date.now())
  let runFailure = $state<string>()

  let started = 0
  let applied = 0
  // A newer in-flight read must not hide a usable result.
  const loadTasks = async () => {
    started += 1
    const mine = started
    try {
      const response = await tasks.listTasks({})
      if (mine > applied) {
        applied = mine
        listed = response.tasks
        now = Date.now()
        taskFailure = undefined
      }
    } catch (error) {
      if (mine > applied) {
        applied = mine
        taskFailure = connectMessage(error)
      }
    }
  }

  const loadIssues = async () => {
    try {
      const response = await issues.listIssues({ includeDismissed: false })
      open = response.issues
      issueFailure = undefined
    } catch (error) {
      issueFailure = connectMessage(error)
    }
  }

  let refreshing = false
  const refresh = async () => {
    if (!refreshing) {
      refreshing = true
      try {
        await Promise.all([loadTasks(), loadIssues()])
      } finally {
        refreshing = false
      }
    }
  }

  $effect(() => {
    void refresh()
    const timer = setInterval(() => void refresh(), refreshMs)
    return () => clearInterval(timer)
  })

  const runNow = async () => {
    runFailure = undefined
    try {
      await tasks.runTask({ name: scan })
    } catch (error) {
      runFailure = connectMessage(error)
    }
    await loadTasks()
  }

  const task = $derived(listed?.find((candidate) => candidate.name === scan))
  const otherRunning = $derived(listed?.find((candidate) => candidate.name !== scan && candidate.state === TaskState.RUNNING))
  const libraryIssues = $derived(open?.filter((issue) => issue.source.startsWith('library.')))
  const unmatched = $derived(libraryIssues?.filter((issue) => issue.source === scan && issue.reason === 'unmatched_folder'))

  const status = $derived.by(() => {
    if (task === undefined) {
      return undefined
    }
    if (task.state === TaskState.RUNNING) {
      return { label: m.library_settings_scan_scanning(), tone: 'info' } as const
    }
    if (task.state === TaskState.PENDING) {
      return {
        label:
          otherRunning === undefined
            ? m.library_settings_scan_waiting()
            : m.library_settings_scan_waiting_for({ task: sourceLabel(otherRunning.name) }),
        tone: 'idle',
      } as const
    }
    if (task.failure !== undefined || task.failures > 0) {
      return { label: m.library_settings_scan_failed(), tone: 'fail' } as const
    }
    return task.finishedAt === undefined
      ? ({ label: m.library_settings_scan_not_run(), tone: 'idle' } as const)
      : ({ label: m.library_settings_scan_idle(), tone: 'ok' } as const)
  })

  const nextRun = $derived.by(() => {
    if (task === undefined) {
      return '—'
    }
    if (task.state === TaskState.RUNNING) {
      return m.library_settings_scan_running_now()
    }
    if (task.state === TaskState.PENDING) {
      return otherRunning === undefined ? m.library_settings_scan_due_now() : m.library_settings_scan_after({ task: sourceLabel(otherRunning.name) })
    }
    if (task.nextAt === undefined) {
      return '—'
    }
    const remaining = timestampDate(task.nextAt).getTime() - now
    if (remaining <= 0) {
      return m.library_settings_scan_due_now()
    }
    const duration = until(remaining)
    return task.failure === undefined && task.failures === 0
      ? m.library_settings_scan_in({ duration })
      : m.library_settings_scan_retry_in({ duration })
  })
</script>

<Panel title={m.library_settings_scan_title()}>
  {#snippet actions()}
    {#if status}<Status label={status.label} tone={status.tone} />{/if}
    <Button disabled={task === undefined || task.queued || task.state === TaskState.PENDING} onclick={runNow} size="sm">
      <Play size="sm" />{m.library_settings_scan_now()}
    </Button>
  {/snippet}
  {#if taskFailure !== undefined}
    <div class="notice">
      <Banner>
        <p><b>{m.library_settings_scan_read_failed()}</b></p>
        <p>{taskFailure}</p>
      </Banner>
      <span class="retry"><Button onclick={loadTasks}>{m.library_settings_try_again()}</Button></span>
    </div>
  {:else if task !== undefined}
    <dl class="facts">
      <div>
        <dt>{m.library_settings_scan_last()}</dt>
        <dd>{task.finishedAt === undefined ? m.library_settings_scan_never() : ago(timestampDate(task.finishedAt), now)}</dd>
      </div>
      <div>
        <dt>{m.library_settings_scan_took()}</dt>
        <dd>
          {task.finishedAt === undefined || task.startedAt === undefined
            ? '—'
            : took(timestampDate(task.finishedAt).getTime() - timestampDate(task.startedAt).getTime())}
        </dd>
      </div>
      <div>
        <dt>{m.library_settings_scan_next()}</dt>
        <dd>{nextRun}</dd>
      </div>
    </dl>
    {#if runFailure !== undefined}<p class="error" role="alert">{runFailure}</p>{/if}
    {#if task.failure !== undefined}
      <div class="failure"><IssueDisplay here="/settings/library" issue={task.failure} /></div>
    {/if}
  {:else if listed === undefined}
    <div aria-busy="true" class="notice"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {/if}
  {#if issueFailure !== undefined}
    <p class="error" role="alert">{m.library_settings_scan_issues_failed({ failure: issueFailure })}</p>
  {:else if unmatched !== undefined && libraryIssues !== undefined}
    <ul class="links">
      <li class={['row', unmatched.length > 0 ? 'wait' : 'ok']}>
        <span class="icon"
          >{#if unmatched.length > 0}<Search size="sm" />{:else}<Check size="sm" />{/if}</span
        >
        <div>
          <b>{unmatched.length > 0 ? m.library_settings_scan_unmatched_count({ count: unmatched.length }) : m.library_settings_scan_all_matched()}</b>
          <p>{m.library_settings_scan_unmatched_hint()}</p>
        </div>
        <Button href="/issues" size="sm">{m.library_settings_scan_match_folders()}</Button>
      </li>
      <li class={['row', libraryIssues.length > 0 ? 'fail' : 'ok']}>
        <span class="icon"
          >{#if libraryIssues.length > 0}<Alert size="sm" />{:else}<Check size="sm" />{/if}</span
        >
        <div>
          <b
            >{libraryIssues.length > 0
              ? m.library_settings_scan_issue_count({ count: libraryIssues.length })
              : m.library_settings_scan_no_issues()}</b
          >
          <p>{m.library_settings_scan_issues_hint()}</p>
        </div>
        <Button href="/issues" size="sm">{m.library_settings_scan_view_issues()}</Button>
      </li>
    </ul>
  {/if}
</Panel>

<style>
  .notice {
    display: grid;
    gap: var(--s-3);
    padding: var(--s-5);
  }

  .retry {
    justify-self: start;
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

  .error {
    padding: 0 var(--s-5) var(--s-4);
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  .failure {
    padding: 0 var(--s-5) var(--s-4);
  }

  .links {
    container-type: inline-size;
    border-top: 1px solid var(--line);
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

  .ok {
    --c: var(--ok);
    --c-soft: var(--ok-soft);
  }

  .wait {
    --c: var(--wait);
    --c-soft: var(--wait-soft);
  }

  .fail {
    --c: var(--fail);
    --c-soft: var(--fail-soft);
  }

  .icon {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: 9px;
    background: var(--c-soft);
    color: var(--c);
  }

  b {
    font: var(--t-subhead);
    font-weight: 600;
  }

  p {
    margin-top: 2px;
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  @media (max-width: 640px) {
    .facts {
      grid-template-columns: 1fr;
    }
  }
</style>
