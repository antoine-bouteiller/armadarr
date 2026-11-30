<script lang="ts">
  import type { HTMLAttributes } from 'svelte/elements'

  type ProgressBarProps = Required<Pick<HTMLAttributes<HTMLElement>, 'aria-label'>> & {
    size?: 'md' | 'sm'
    tone?: 'check' | 'fail' | 'idle' | 'info' | 'ok' | 'wait'
    value: number
  }

  const { 'aria-label': ariaLabel, size = 'md', tone, value }: ProgressBarProps = $props()

  const clamped = $derived(Math.min(1, Math.max(0, value)))
</script>

<div
  aria-label={ariaLabel}
  aria-valuemax={100}
  aria-valuemin={0}
  aria-valuenow={Math.round(clamped * 100)}
  class={['bar', size, tone]}
  role="progressbar"
>
  <i style:width="{clamped * 100}%"></i>
</div>

<style>
  .bar {
    --c: var(--accent);
    height: 6px;
    border-radius: var(--r-pill);
    background: var(--surface-3);
    overflow: hidden;
  }

  .sm {
    height: 4px;
  }

  i {
    display: block;
    height: 100%;
    border-radius: inherit;
    background: var(--c);
    transition: width var(--dur-slow) var(--ease-out);
  }

  .info {
    --c: var(--info);
  }

  .idle {
    --c: var(--idle);
  }

  .wait {
    --c: var(--wait);
  }

  .check {
    --c: var(--check);
  }

  .ok {
    --c: var(--ok);
  }

  .fail {
    --c: var(--fail);
  }
</style>
