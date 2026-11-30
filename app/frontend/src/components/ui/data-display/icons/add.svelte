<svelte:options namespace="svg" />

<script lang="ts">
  import type { IconProps } from './icon-types'
  import Icon from './icon.svelte'

  const props: IconProps = $props()
</script>

<Icon {...props}>
  <path d="M12.001 4.00101V20.001" />
  <path d="M20.001 12.001L4.00098 12.001" />
</Icon>
