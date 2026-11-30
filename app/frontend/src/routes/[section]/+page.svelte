<script lang="ts">
  import Placeholder from '@/components/placeholder/placeholder.svelte'

  import type { PageProps } from './$types'

  const { data }: PageProps = $props()
</script>

<Placeholder item={data.item} />
