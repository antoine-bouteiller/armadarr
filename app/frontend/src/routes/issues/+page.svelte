<script lang="ts">
  import { page } from '$app/state'

  import Issues from '@/features/issues/issues.svelte'
  import { issueClient } from '@/lib/client/api'
</script>

<Issues client={issueClient} target={page.url.hash.slice(1)} />
