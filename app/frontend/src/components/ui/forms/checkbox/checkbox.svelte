<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'

  type CheckboxProps = Pick<HTMLInputAttributes, 'aria-label' | 'disabled'> & {
    checked?: boolean
    indeterminate?: boolean
  }

  let { checked = $bindable(false), indeterminate = $bindable(false), ...rest }: CheckboxProps = $props()
</script>

<input {...rest} class="checkbox" type="checkbox" bind:checked bind:indeterminate />

<style>
  .checkbox {
    width: 16px;
    height: 16px;
    margin: 0;
    accent-color: var(--accent);
  }

  .checkbox:disabled {
    opacity: 0.45;
  }
</style>
