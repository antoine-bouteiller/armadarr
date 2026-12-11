<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'

  import Search from '@/components/ui/data-display/icons/search.svelte'
  import Kbd from '@/components/ui/data-display/kbd/kbd.svelte'

  type SearchInputProps = Pick<HTMLInputAttributes, 'autocomplete' | 'placeholder'> & {
    label: string
    value?: string
    size?: 'md' | 'sm'
    shortcut?: string
    ref?: HTMLInputElement | null
  }

  let { label, ref = $bindable(null), shortcut, size = 'md', value = $bindable(''), ...rest }: SearchInputProps = $props()
</script>

<label class={['search', size]}>
  <Search size={size === 'sm' ? 'sm' : 'md'} />
  <span class="visually-hidden">{label}</span>
  <input {...rest} bind:this={ref} bind:value />
  {#if shortcut}
    <span aria-hidden="true" class="shortcut"><Kbd>{shortcut}</Kbd></span>
  {/if}
</label>

<style>
  .search {
    flex: 1;
    max-width: 520px;
    display: flex;
    align-items: center;
    gap: var(--s-2);
    height: 38px;
    padding: 0 var(--s-3);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    border: 1px solid transparent;
    color: var(--text-muted);
    transition:
      border-color var(--dur-fast),
      background-color var(--dur-fast),
      box-shadow var(--dur-fast);
  }

  .sm {
    max-width: 280px;
    height: 36px;
  }

  .search:focus-within {
    border-color: var(--line-strong);
    background: var(--surface-1);
  }

  .search:has(input:focus-visible) {
    box-shadow: var(--focus-ring);
  }

  input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    box-shadow: none;
    background: none;
    color: var(--text);
  }

  input::placeholder {
    color: var(--text-faint);
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    margin: -1px;
    padding: 0;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  @media (max-width: 860px) {
    .search:not(.sm) {
      max-width: none;
    }

    .shortcut {
      display: none;
    }
  }
</style>
