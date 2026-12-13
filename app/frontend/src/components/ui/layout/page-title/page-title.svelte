<script lang="ts">
  import type { HTMLAttributes } from 'svelte/elements'

  type PageTitleProps = HTMLAttributes<HTMLHeadingElement> & {
    ref?: HTMLHeadingElement
  }

  let { children, ref = $bindable(), ...rest }: PageTitleProps = $props()
</script>

<h1 {...rest} bind:this={ref}>{@render children?.()}</h1>

<style>
  h1 {
    font: var(--t-title1);
    letter-spacing: var(--t-title1-track);
  }

  @media (max-width: 860px) {
    h1 {
      font: var(--t-title2);
      letter-spacing: var(--t-title2-track);
    }
  }
</style>
