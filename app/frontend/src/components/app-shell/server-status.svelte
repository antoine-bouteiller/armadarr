<script lang="ts">
  import { Status } from '@/gen/armadarr/v1/health_pb'
  import type { CheckResponse } from '@/gen/armadarr/v1/health_pb'

  const { check }: { check: Promise<CheckResponse> } = $props()
</script>

{#snippet line(tone: 'idle' | 'ok' | 'fail', label: string)}
  <p class={['server', tone]} role="status">{label}</p>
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
</style>
