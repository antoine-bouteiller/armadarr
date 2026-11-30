<script lang="ts">
  import type { Snippet } from 'svelte'

  import type { IconProps } from './icon-types'

  const { 'aria-label': ariaLabel, children, size = 'md' }: IconProps & { children: Snippet } = $props()
</script>

<!-- An owner may set --owner-icon-size and --owner-icon-stroke on its own DOM to override the size scale. -->
<svg
  aria-hidden={ariaLabel === undefined ? true : undefined}
  aria-label={ariaLabel}
  class={['icon', size]}
  role={ariaLabel === undefined ? undefined : 'img'}
  viewBox="0 0 24 24"
  xmlns="http://www.w3.org/2000/svg"
>
  {@render children()}
</svg>

<style>
  .icon {
    --size: 18px;
    flex: none;
    width: var(--owner-icon-size, var(--size));
    height: var(--owner-icon-size, var(--size));
    fill: none;
    stroke: currentColor;
    stroke-width: var(--owner-icon-stroke, 1.5);
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .xs {
    --size: 13px;
  }

  .sm {
    --size: 15px;
  }

  .lg {
    --size: 28px;
  }

  .xl {
    --size: 36px;
  }
</style>
