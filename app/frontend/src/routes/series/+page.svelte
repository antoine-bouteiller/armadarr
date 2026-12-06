<script lang="ts">
  import SeriesGrid from '@/features/library/series-grid.svelte'
  import { libraryClient } from '@/lib/client/api'
</script>

<SeriesGrid client={libraryClient} />
