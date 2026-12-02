<svelte:options namespace="svg" />

<script lang="ts">
  import type { IconProps } from './icon-types'
  import Icon from './icon.svelte'

  const props: IconProps = $props()
</script>

<Icon {...props}>
  <path d="M4 5L20 5" />
  <path d="M4 12L20 12" />
  <path d="M4 19L20 19" />
</Icon>
