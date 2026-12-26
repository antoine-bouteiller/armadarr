<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import { onMount } from 'svelte'

  import ProgressBar from '@/components/ui/data-display/progress-bar/progress-bar.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { formatBytes } from '@/features/downloads/format'
  import type { SystemService } from '@/gen/armadarr/v1/system_pb'
  import { numberFormat } from '@/lib/i18n/format'
  import { m } from '@/lib/paraglide/messages'

  import { ServerStatus } from './server-status.svelte'

  const { client }: { client: Client<typeof SystemService> } = $props()
  const server = new ServerStatus()
  const status = $derived(server.value)

  onMount(() => {
    const controller = new AbortController()
    void server.watch(client, controller.signal)
    return () => controller.abort()
  })

  const tone = (ratio: number) => {
    if (ratio >= 0.95) {
      return 'fail'
    }
    return ratio >= 0.85 ? 'wait' : 'ok'
  }
  const memory = $derived(status && status.memoryTotalBytes > 0n ? Number(status.memoryUsedBytes) / Number(status.memoryTotalBytes) : undefined)
</script>

{#snippet vital(label: string, value: string, detail: string, ratio?: number)}
  <div>
    <dt>{label}</dt>
    <dd>
      <b>{value}</b>
      {#if detail}<span>{detail}</span>{/if}
      {#if ratio !== undefined}<ProgressBar aria-label={label} value={ratio} tone={tone(ratio)} />{/if}
    </dd>
  </div>
{/snippet}

<Panel title={m.home_server()}>
  {#if server.failure}
    <Banner>{server.failure}</Banner>
  {:else if !status}
    <div class="loading" aria-busy="true"><Skeleton width="35%" /><Skeleton width="70%" /></div>
  {:else}
    <dl>
      {@render vital(
        m.home_cpu(),
        status.cpuUsage === undefined ? '—' : numberFormat({ style: 'percent' }).format(status.cpuUsage),
        status.cpuCores > 0 ? m.home_cores({ count: status.cpuCores }) : '',
        status.cpuUsage
      )}
      {@render vital(
        m.home_memory(),
        memory === undefined ? '—' : formatBytes(status.memoryUsedBytes),
        memory === undefined ? '' : m.home_of_total({ size: formatBytes(status.memoryTotalBytes) }),
        memory
      )}
    </dl>
    {#if status.filesystems.length}
      <ul aria-label={m.home_disk_space()}>
        {#each status.filesystems as fs (fs.mountPoint)}
          {@const usable = fs.usedBytes + fs.availableBytes}
          {@const used = usable > 0n ? Number(fs.usedBytes) / Number(usable) : 0}
          <li>
            <p>
              <b title={fs.mountPoint}>{fs.mountPoint}</b>
              {#if fs.unavailable}
                <span>{m.home_unavailable()}</span>
              {:else}
                <span class={tone(used)}>{m.home_free({ free: formatBytes(fs.availableBytes), size: formatBytes(fs.sizeBytes) })}</span>
              {/if}
            </p>
            {#if !fs.unavailable}<ProgressBar aria-label={fs.mountPoint} value={used} tone={tone(used)} />{/if}
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</Panel>

<style>
  dl,
  .loading,
  ul {
    display: grid;
    gap: var(--s-4);
    padding: var(--s-4) var(--s-5);
  }
  dl {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  dt,
  span {
    color: var(--text-muted);
    font: var(--t-footnote);
  }
  dd {
    margin-top: 2px;
  }
  dd b {
    display: inline-block;
    margin-bottom: var(--s-2);
    font: var(--t-title3);
  }
  ul {
    grid-template-columns: minmax(0, 1fr);
    border-top: 1px solid var(--line);
  }
  p {
    display: flex;
    justify-content: space-between;
    gap: var(--s-3);
    margin-bottom: var(--s-2);
  }
  p b {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font: 600 12px / 1.3 var(--font-mono);
  }
  p span {
    flex-shrink: 0;
  }
  .wait {
    color: var(--wait);
  }
  .fail {
    color: var(--fail);
  }
</style>
