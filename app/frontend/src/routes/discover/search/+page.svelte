<script lang="ts">
  import SearchPage from '@/features/search/search-page.svelte'
  import { requestClient } from '@/lib/client/api'
</script>

<SearchPage client={requestClient} />
