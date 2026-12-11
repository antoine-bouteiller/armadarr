<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Play from '@/components/ui/data-display/icons/play.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { ago } from '@/features/issues/age'
  import { connectMessage } from '@/features/issues/connect-message'
  import IssueDisplay from '@/features/issues/issue-display.svelte'
  import { sourceLabel } from '@/features/issues/source-label'
  import { TaskState } from '@/gen/armadarr/v1/tasks_pb'
  import type { Task, TaskService } from '@/gen/armadarr/v1/tasks_pb'
  import { m } from '@/lib/paraglide/messages'

  import { took, until } from './format'

  const refreshMs = 5000

  const { client }: { client: Client<typeof TaskService> } = $props()

  let listed = $state.raw<readonly Task[]>()
  let listFailure = $state<string>()
  let now = $state(Date.now())
  let runFailure = $state.raw<{ message: string; name: string }>()

  let started = 0
  let applied = 0
  // A newer in-flight read must not hide a usable result.
  const load = async () => {
    started += 1
    const mine = started
    try {
      const { tasks } = await client.listTasks({})
      if (mine > applied) {
        applied = mine
        listed = tasks
        now = Date.now()
        listFailure = undefined
      }
    } catch (error) {
      if (mine > applied) {
        applied = mine
        listFailure = connectMessage(error)
      }
    }
  }

  let refreshing = false
  const refresh = async () => {
    if (!refreshing) {
      refreshing = true
      try {
        await load()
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

  const runNow = async (task: Task) => {
    runFailure = undefined
    try {
      await client.runTask({ name: task.name })
    } catch (error) {
      runFailure = { message: connectMessage(error), name: task.name }
    }
    await load()
  }

  const runningLabel = $derived.by(() => {
    const current = listed?.find((task) => task.state === TaskState.RUNNING)
    return current === undefined ? undefined : sourceLabel(current.name)
  })

  const stateOf = (task: Task) => {
    if (task.state === TaskState.RUNNING) {
      return { label: task.queued ? m.tasks_running_queued() : m.tasks_running(), tone: 'info' } as const
    }
    if (task.state === TaskState.PENDING) {
      return { label: runningLabel === undefined ? m.tasks_waiting() : m.tasks_waiting_for({ name: runningLabel }), tone: 'idle' } as const
    }
    if (task.failure !== undefined || task.failures > 0) {
      return { label: m.tasks_failed(), tone: 'fail' } as const
    }
    return task.finishedAt === undefined
      ? ({ label: m.tasks_not_run(), tone: 'idle' } as const)
      : ({ label: m.tasks_succeeded(), tone: 'ok' } as const)
  }

  const nextRun = (task: Task) => {
    if (task.state === TaskState.RUNNING) {
      return m.tasks_running_now()
    }
    if (task.state === TaskState.PENDING) {
      return runningLabel === undefined ? m.tasks_due_now() : m.tasks_after({ name: runningLabel })
    }
    if (task.nextAt === undefined) {
      return '—'
    }
    const remaining = timestampDate(task.nextAt).getTime() - now
    if (remaining <= 0) {
      return m.tasks_due_now()
    }
    const duration = until(remaining)
    return task.failure === undefined && task.failures === 0 ? m.tasks_in({ duration }) : m.tasks_retry_in({ duration })
  }
</script>

<Panel title={m.tasks_title()}>
  {#if listFailure !== undefined}
    <div class="notice">
      <Banner>
        <p><b>{m.tasks_list_failed()}</b></p>
        <p>{listFailure}</p>
      </Banner>
      <span class="retry"><Button onclick={load}>{m.tasks_try_again()}</Button></span>
    </div>
  {/if}
  {#if listed !== undefined}
    <ul class="list">
      {#each listed as task (task.name)}
        {@const state = stateOf(task)}
        <li class="row">
          <div class="name">
            <b>{sourceLabel(task.name)}</b>
            <Status label={state.label} tone={state.tone} />
          </div>
          <dl class="times">
            <div>
              <dt>{m.tasks_last_run()}</dt>
              <dd>
                {#if task.finishedAt === undefined}
                  {m.tasks_never()}
                {:else}
                  <time datetime={timestampDate(task.finishedAt).toISOString()}>{ago(timestampDate(task.finishedAt), now)}</time>
                  {#if task.startedAt !== undefined}
                    <small>{took(timestampDate(task.finishedAt).getTime() - timestampDate(task.startedAt).getTime())}</small>
                  {/if}
                {/if}
              </dd>
            </div>
            <div>
              <dt>{m.tasks_next_run()}</dt>
              <dd>{nextRun(task)}</dd>
            </div>
          </dl>
          <span class="run">
            <Button
              aria-label={m.tasks_run_now_for({ name: sourceLabel(task.name) })}
              disabled={task.queued || task.state === TaskState.PENDING}
              onclick={() => runNow(task)}
              size="sm"
            >
              <Play size="sm" />{m.tasks_run_now()}
            </Button>
          </span>
          {#if runFailure?.name === task.name}<p class="error" role="alert">{runFailure.message}</p>{/if}
          {#if task.failure !== undefined}
            <div class="failure"><IssueDisplay here="/settings/tasks" issue={task.failure} /></div>
          {/if}
        </li>
      {/each}
    </ul>
  {:else if listFailure === undefined}
    <div aria-busy="true" class="notice"><Skeleton width="40%" /><Skeleton width="70%" /></div>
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

  .list {
    container-type: inline-size;
  }

  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr) auto;
    align-items: start;
    gap: var(--s-3) var(--s-5);
    padding: var(--s-4) var(--s-5);
  }

  .row:not(:first-child) {
    border-top: 1px solid var(--line);
  }

  .name {
    display: grid;
    justify-items: start;
    gap: var(--s-1);
  }

  .name :global(.status) {
    color: var(--text-muted);
    font: var(--t-footnote);
    white-space: normal;
  }

  b,
  dd {
    font: var(--t-subhead);
    font-weight: 600;
  }

  .times {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--s-3);
  }

  dt,
  small {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  small {
    display: block;
    font-weight: 400;
  }

  .run {
    align-self: center;
  }

  .error {
    grid-column: 1 / -1;
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  .failure {
    grid-column: 1 / -1;
  }

  @container (max-width: 540px) {
    .row {
      grid-template-columns: minmax(0, 1fr) auto;
    }

    .times {
      grid-column: 1 / -1;
      grid-row: 2;
    }
  }
</style>
