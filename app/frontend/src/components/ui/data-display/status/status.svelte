<script lang="ts">
  interface StatusProps {
    detail?: string
    label: string
    tone: 'check' | 'fail' | 'idle' | 'info' | 'ok' | 'wait'
  }

  const { detail, label, tone }: StatusProps = $props()
</script>

<span class={['status', tone]}>
  <span class="label">{label}</span>
  {#if detail !== undefined}
    <small class="detail">{detail}</small>
  {/if}
</span>

<style>
  .status {
    display: inline-grid;
    grid-template-columns: auto auto;
    column-gap: 6px;
    align-items: center;
    justify-items: start;
    font: var(--t-subhead);
    white-space: nowrap;
  }

  .status::before {
    content: '';
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--c);
  }

  .detail {
    grid-column: 2;
    margin-top: 2px;
    color: var(--text-faint);
    font: var(--t-footnote);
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
