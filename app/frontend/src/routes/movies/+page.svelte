<script lang="ts">
  import MovieGrid from '@/features/library/movie-grid.svelte'
  import { libraryClient } from '@/lib/client/api'
</script>

<MovieGrid client={libraryClient} />
