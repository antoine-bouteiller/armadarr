<svelte:options namespace="svg" />

<script lang="ts">
  import type { IconProps } from './icon-types'
  import Icon from './icon.svelte'

  const props: IconProps = $props()
</script>

<Icon {...props}>
  <path d="M18.9991 19L5 5.00098" />
  <path d="M19 5L5.00092 18.999" />
</Icon>
