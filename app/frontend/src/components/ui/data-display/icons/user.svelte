<svelte:options namespace="svg" />

<script lang="ts">
  import type { IconProps } from './icon-types'
  import Icon from './icon.svelte'

  const props: IconProps = $props()
</script>

<Icon {...props}>
  <path d="M17 8.5C17 11.2614 14.7614 13.5 12 13.5C9.23858 13.5 7 11.2614 7 8.5C7 5.73858 9.23858 3.5 12 3.5C14.7614 3.5 17 5.73858 17 8.5Z" />
  <path d="M19 20.5C19 17.4624 15.866 15 12 15C8.13401 15 5 17.4624 5 20.5" />
</Icon>
