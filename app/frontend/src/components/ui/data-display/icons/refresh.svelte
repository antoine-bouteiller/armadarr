<svelte:options namespace="svg" />

<script lang="ts">
  import type { IconProps } from './icon-types'
  import Icon from './icon.svelte'

  const props: IconProps = $props()
</script>

<Icon {...props}>
  <path d="M21.168 8C19.625 4.468 16.1 2 12 2C6.815 2 2.551 5.947 2.049 11" />
  <path d="M17 8H21.4C21.731 8 22 7.731 22 7.4V3" />
  <path d="M2.881 16C4.425 19.532 7.949 22 12.049 22C17.235 22 21.498 18.053 22 13" />
  <path d="M7.049 16H2.649C2.318 16 2.049 16.269 2.049 16.6V21" />
</Icon>
