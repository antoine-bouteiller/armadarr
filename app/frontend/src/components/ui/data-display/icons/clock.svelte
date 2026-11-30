<svelte:options namespace="svg" />

<script lang="ts">
  import type { IconProps } from './icon-types'
  import Icon from './icon.svelte'

  const props: IconProps = $props()
</script>

<Icon {...props}>
  <circle cx="12" cy="12" r="10" />
  <path d="M12 8V12L14 14" />
</Icon>
