<script lang="ts">
  import { goto } from '$app/navigation'

  import Movie from '@/features/library/movie.svelte'
  import { libraryClient, profileClient } from '@/lib/client/api'

  import type { PageProps } from './$types'

  const { data }: PageProps = $props()
</script>

<!-- Another movie's page reuses this one, so each id starts from a clean state. -->
{#key data.id}
  <Movie client={libraryClient} id={data.id} ondeleted={() => void goto('/movies')} profiles={profileClient} />
{/key}
