<script lang="ts">
  import { goto } from '$app/navigation'
  import { page } from '$app/state'
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'
  import { onDestroy, untrack } from 'svelte'

  import { titleHref } from '@/features/library/title-id'
  import TitleState from '@/features/library/title-state.svelte'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryService } from '@/gen/armadarr/v1/library_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import { resolveBack } from './back-link'
  import BackLink from './back-link.svelte'

  interface Props {
    client: Client<typeof LibraryService>
    /** The library id the old address names. */
    id: number
    kind: LibraryMediaKind
  }

  const { client, id, kind }: Props = $props()

  let gone = $state(false)
  let failure = $state<string>()

  let generation = 0
  onDestroy(() => {
    generation += 1
  })

  const getTmdbId = async (libraryId: number, mediaKind: LibraryMediaKind) => {
    if (mediaKind === LibraryMediaKind.MOVIE) {
      const { movie } = await client.getMovie({ id: libraryId })
      return movie?.tmdbId
    }
    const { series } = await client.getSeries({ id: libraryId })
    return series?.tmdbId
  }

  const load = async () => {
    const mine = ++generation
    const lookup = { id, kind, url: untrack(() => page.url.href) }
    const current = () => mine === generation && id === lookup.id && kind === lookup.kind && page.url.href === lookup.url
    gone = false
    failure = undefined
    try {
      const tmdbId = await getTmdbId(lookup.id, lookup.kind)
      if (!current()) {
        return
      }
      if (tmdbId === undefined) {
        gone = true
        return
      }
      await goto(titleHref(lookup.kind, tmdbId), { replaceState: true })
    } catch (error) {
      if (current()) {
        gone = ConnectError.from(error).code === Code.NotFound
        failure = gone ? undefined : connectMessage(error)
      }
    }
  }

  $effect(() => {
    void load()
  })
</script>

<div class="page">
  <BackLink target={resolveBack({ kind, libraryBlock: true })} />
  <TitleState
    {failure}
    gone={gone ? { text: m.library_may_be_deleted(), title: m.library_not_in_library() } : undefined}
    loading
    onretry={load}
    unreadable={m.library_title_unreadable()}
  />
</div>

<style>
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s-5);
    min-width: 0;
    padding-bottom: var(--s-12);
  }
</style>
