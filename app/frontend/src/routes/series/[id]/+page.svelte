<script lang="ts">
  import TitleRedirect from '@/features/requests/title-redirect.svelte'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import { libraryClient } from '@/lib/client/api'

  import type { PageProps } from './$types'

  const { data }: PageProps = $props()
</script>

<!-- The title page is keyed by TMDB id. This address stays for links that carry a library id. -->
<TitleRedirect client={libraryClient} id={data.id} kind={LibraryMediaKind.SERIES} />
