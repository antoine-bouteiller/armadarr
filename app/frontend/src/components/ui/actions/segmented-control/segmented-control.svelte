<script lang="ts" generics="T extends string">
  import type { Component } from 'svelte'

  import type { IconProps } from '@/components/ui/data-display/icons/icon-types'

  interface Option {
    ariaLabel?: string
    icon?: Component<IconProps>
    label: string
    value: T
  }

  interface Props {
    'aria-label': string
    /** Shows icons only; each label stays the button's accessible name and tooltip. */
    iconOnly?: boolean
    options: readonly Option[]
    value: T
    width?: 'auto' | 'full'
  }

  let { 'aria-label': ariaLabel, iconOnly = false, options, value = $bindable(), width = 'auto' }: Props = $props()
</script>

<div aria-label={ariaLabel} class={['group', width]} role="group">
  {#each options as option (option.value)}
    <button
      aria-label={option.ariaLabel}
      aria-pressed={option.value === value}
      class="segment"
      onclick={() => (value = option.value)}
      title={iconOnly ? (option.ariaLabel ?? option.label) : undefined}
      type="button"
    >
      {#if option.icon}<option.icon size="sm" />{/if}
      <span class={{ 'visually-hidden': iconOnly }}>{option.label}</span>
    </button>
  {/each}
</div>

<style>
  .group {
    display: inline-flex;
    gap: 2px;
    padding: 3px;
    border-radius: var(--r-btn);
    background: var(--surface-3);
  }

  .full {
    display: flex;
    width: 100%;
  }

  .segment {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    height: 28px;
    padding: 0 var(--s-3);
    border-radius: 8px;
    color: var(--text-muted);
    font: var(--t-footnote);
    transition:
      color var(--dur-fast),
      background-color var(--dur-fast);
  }

  .full .segment {
    flex: 1;
    padding: 0;
  }

  .segment:hover {
    color: var(--text);
  }

  .segment[aria-pressed='true'] {
    background: var(--surface-1);
    color: var(--text);
    box-shadow: var(--shadow-card);
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
</style>
