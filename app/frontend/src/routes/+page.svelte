<script lang="ts">
  import { navGroups } from '@/components/navigation/nav-items'
  import Placeholder from '@/components/placeholder/placeholder.svelte'

  const [today] = navGroups.flatMap((group) => group.items)
</script>

{#if today}<Placeholder item={today} />{/if}
