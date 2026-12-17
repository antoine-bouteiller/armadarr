<script lang="ts">
  import Subtitles from '@/features/subtitles/subtitles.svelte'
  import { subtitlesClient } from '@/lib/client/api'
</script>

<Subtitles client={subtitlesClient} />
