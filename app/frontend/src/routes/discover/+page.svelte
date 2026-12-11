<script lang="ts">
  import Discover from '@/features/requests/discover.svelte'
  import { requestClient } from '@/lib/client/api'
</script>

<Discover client={requestClient} />
