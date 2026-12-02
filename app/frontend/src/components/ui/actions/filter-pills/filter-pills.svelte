<script lang="ts" generics="T extends string">
  interface Option {
    count?: number
    label: string
    value: T
  }

  interface Props {
    'aria-label': string
    options: readonly Option[]
    value: T
  }

  let { 'aria-label': ariaLabel, options, value = $bindable() }: Props = $props()
</script>

<div aria-label={ariaLabel} class="pills" role="group">
  {#each options as option (option.value)}
    <button aria-pressed={option.value === value} class="pill" onclick={() => (value = option.value)} type="button">
      {option.label}
      {#if option.count !== undefined}<span class="count">{option.count}</span>{/if}
    </button>
  {/each}
</div>

<style>
  .pills {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s-1);
  }

  .pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 32px;
    padding: 0 var(--s-3);
    border-radius: var(--r-pill);
    color: var(--text-muted);
    font: var(--t-subhead);
    transition:
      background-color var(--dur-fast),
      color var(--dur-fast);
  }

  .pill:hover {
    background: var(--surface-2);
    color: var(--text);
  }

  .pill[aria-pressed='true'] {
    background: var(--accent-soft);
    color: var(--accent-text);
  }

  .count {
    color: var(--text-faint);
    font: var(--t-caption);
  }

  .pill[aria-pressed='true'] .count {
    color: inherit;
    opacity: 0.8;
  }

  @media (max-width: 640px) {
    .pills {
      min-width: 0;
      max-width: 100%;
      flex-wrap: nowrap;
      overflow-x: auto;
      scrollbar-width: none;
    }

    .pill {
      flex: none;
      white-space: nowrap;
    }
  }
</style>
