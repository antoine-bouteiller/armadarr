<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { HTMLAttributes } from 'svelte/elements'

  type ErrorTextProps = Omit<HTMLAttributes<HTMLParagraphElement>, 'children' | 'class' | 'role'> & {
    children: Snippet
    ref?: HTMLParagraphElement
  }

  let { children, ref = $bindable(), ...rest }: ErrorTextProps = $props()
</script>

<p {...rest} bind:this={ref} class="error" role="alert">{@render children()}</p>

<style>
  .error {
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }
</style>
