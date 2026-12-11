<script lang="ts">
  import TitlePage from '@/features/requests/title-page.svelte'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import { libraryClient, librarySettingsClient, profileClient, requestAdminClient, requestClient } from '@/lib/client/api'

  import type { PageProps } from './$types'

  const { data }: PageProps = $props()
</script>

<!-- Another series' page reuses this one, so each id starts from a clean state. -->
{#key data.tmdb}
  <TitlePage
    admin={requestAdminClient}
    kind={LibraryMediaKind.SERIES}
    library={libraryClient}
    profiles={profileClient}
    requests={requestClient}
    settings={librarySettingsClient}
    surface={data.surface}
    tmdb={data.tmdb}
  />
{/key}
