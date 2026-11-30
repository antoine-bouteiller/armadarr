<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import { Status } from '@/gen/armadarr/v1/health_pb'
  import type { HealthService } from '@/gen/armadarr/v1/health_pb'

  const { health }: { health: Client<typeof HealthService> } = $props()

  const check = $derived(health.check({}))
</script>

{#snippet line(tone: 'idle' | 'ok' | 'fail', label: string)}
  <p class={['server', tone]} role="status" title={label}><span class="label">{label}</span></p>
{/snippet}

{#await check}
  {@render line('idle', 'Connecting to the server')}
{:then response}
  {#if response.status === Status.OK}
    {@render line('ok', 'Server connected')}
  {:else}
    {@render line('fail', 'Server status unknown')}
  {/if}
{:catch}
  {@render line('fail', 'Server unreachable')}
{/await}

<style>
  .server {
    display: flex;
    align-items: center;
    gap: var(--s-2);
    padding: 0 var(--s-2);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .server::before {
    content: '';
    flex: none;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--tone);
  }

  .idle {
    --tone: var(--idle);
  }

  .ok {
    --tone: var(--ok);
  }

  .fail {
    --tone: var(--fail);
  }

  @media (max-width: 860px) {
    .server {
      justify-content: center;
      padding: 0;
    }

    .label {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  }
</style>
