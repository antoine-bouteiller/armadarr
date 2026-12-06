<script lang="ts">
  import { goto } from '$app/navigation'

  import Series from '@/features/library/series.svelte'
  import { libraryClient, profileClient } from '@/lib/client/api'

  import type { PageProps } from './$types'

  const { data }: PageProps = $props()
</script>

<!-- Another series' page reuses this one, so each id starts from a clean state. -->
{#key data.id}
  <Series client={libraryClient} id={data.id} ondeleted={() => void goto('/series')} profiles={profileClient} />
{/key}
