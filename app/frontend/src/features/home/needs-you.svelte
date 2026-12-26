<script lang="ts">
  import { timestampMs } from '@bufbuild/protobuf/wkt'
  import type { Component } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import Captions from '@/components/ui/data-display/icons/captions.svelte'
  import Clock from '@/components/ui/data-display/icons/clock.svelte'
  import type { IconProps } from '@/components/ui/data-display/icons/icon-types'
  import Inbox from '@/components/ui/data-display/icons/inbox.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import IssueDisplay from '@/features/issues/issue-display.svelte'
  import { requestWhat } from '@/features/requests/request-list'
  import { DownloadStatus } from '@/gen/armadarr/v1/download_clients_pb'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import type { MediaRequest } from '@/gen/armadarr/v1/requests_pb'
  import { m } from '@/lib/paraglide/messages'
  import { getLocale } from '@/lib/paraglide/runtime'

  import type { QueueRow } from './queue-rows'

  interface Props {
    count?: number
    failures: string[]
    issues?: Issue[]
    missingSubtitles: number
    pending?: MediaRequest[]
    problems: QueueRow[]
  }
  const { count, failures, issues = [], missingSubtitles, pending = [], problems }: Props = $props()

  const oldestAge = (minutes: number) => {
    if (minutes < 1) {
      return m.home_oldest_now()
    }
    if (minutes < 60) {
      return m.home_oldest_minutes({ count: minutes })
    }
    if (minutes < 1440) {
      return m.home_oldest_hours({ count: Math.floor(minutes / 60) })
    }
    return m.home_oldest_days({ count: Math.floor(minutes / 1440) })
  }

  const requestDetail = $derived.by(() => {
    const names = pending.slice(0, 3).map(requestWhat)
    if (pending.length > names.length) {
      names.push(m.home_more())
    }
    const titles = new Intl.ListFormat(getLocale()).format(names)
    const requested = pending[0]?.requestedAt
    if (!requested) {
      return titles
    }
    const minutes = Math.floor((Date.now() - timestampMs(requested)) / 60_000)
    return `${titles}. ${oldestAge(minutes)}`
  })
</script>

{#snippet row(Icon: Component<IconProps>, tone: string, title: string, detail: string, href: string, action: string)}
  <li class="entry">
    <span class={['dot', tone]}><Icon size="sm" /></span>
    <div>
      <b>{title}</b>
      {#if detail}<p>{detail}</p>{/if}
    </div>
    <Button {href} size="sm">{action}</Button>
  </li>
{/snippet}

<Panel title={m.home_needs_you()}>
  {#snippet actions()}
    {#if count}<span class="count">{m.home_item_count({ count })}</span>{/if}
  {/snippet}
  {#if failures.length}
    <Banner>
      {#each failures as failure}<p>{failure}</p>{/each}
    </Banner>
  {/if}
  {#if count === 0}
    <p class="clear">{m.home_empty()}</p>
  {:else}
    <ul>
      {#each issues.slice(0, 3) as issue (issue.id)}
        <li><IssueDisplay here="/" {issue} variant="row" /></li>
      {/each}
      {#if issues.length > 3}
        {@render row(Alert, 'fail', m.home_more_issues({ count: issues.length - 3 }), '', '/issues', m.home_view_all())}
      {/if}
      {#each problems as { key, item } (key)}
        {@const failed = item.status === DownloadStatus.FAILED}
        {@render row(
          failed ? Alert : Clock,
          failed ? 'fail' : 'wait',
          failed ? m.home_failed({ name: item.name }) : m.home_stalled({ name: item.name }),
          item.message,
          '/downloads',
          m.home_open()
        )}
      {/each}
      {#if missingSubtitles}
        {@render row(Captions, 'wait', m.subtitles_missing(), m.home_missing_count({ count: missingSubtitles }), '/subtitles', m.home_review())}
      {/if}
      {#if pending.length}
        {@render row(Inbox, 'check', m.home_requests({ count: pending.length }), requestDetail, '/requests', m.home_review())}
      {/if}
    </ul>
    {#if count === undefined && failures.length === 0}
      <div class="loading" aria-busy="true"><Skeleton width="55%" /></div>
    {/if}
  {/if}
</Panel>

<style>
  li,
  .loading {
    padding: var(--s-4) var(--s-5);
  }
  li + li {
    border-top: 1px solid var(--line);
  }
  .entry {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s-3);
  }
  .dot {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: 9px;
  }
  .fail {
    background: var(--fail-soft);
    color: var(--fail);
  }
  .wait {
    background: var(--wait-soft);
    color: var(--wait);
  }
  .check {
    background: var(--check-soft);
    color: var(--check);
  }
  b {
    font: var(--t-subhead);
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .count,
  p {
    color: var(--text-muted);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }
  .clear {
    padding: var(--s-8) var(--s-5);
    font: var(--t-body);
  }
</style>
