<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import { getAbortSignal } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import PageHeader from '@/components/ui/layout/page-header/page-header.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { episodeCode } from '@/features/library/format'
  import { languageName } from '@/features/library/media-format'
  import { mediaHref } from '@/features/library/title-id'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import type { SubtitlesService } from '@/gen/armadarr/v1/subtitles_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  const { client }: { client: Client<typeof SubtitlesService> } = $props()
  const missing = $derived(client.listMissingSubtitles({}, { signal: getAbortSignal() }))
</script>

<svelte:head>
  <title>{m.nav_page_title({ name: m.subtitles_missing() })}</title>
</svelte:head>

<PageHeader title={m.subtitles_missing()} lede={m.subtitles_lede()} />
<Panel aria-label={m.subtitles_files()}>
  {#await missing}
    <Skeleton />
  {:then { files }}
    {#if files.length}
      <ul>
        {#each files as file (file.mediaFileId)}
          {@const title =
            file.kind === LibraryMediaKind.SERIES ? `${file.title} · ${episodeCode(file.seasonNumber, file.episodeNumber)}` : file.title}
          <li>
            <div>
              <b>{title}</b>
              <p>{file.languages.map((code) => languageName(code)).join(', ')}</p>
            </div>
            <Button aria-label={m.subtitles_open({ title })} href={mediaHref(file.kind, file.tmdbId, file.mediaFileId)} size="sm">
              {m.issues_fix_open_file()}
            </Button>
          </li>
        {/each}
      </ul>
    {:else}
      <EmptyState title={m.subtitles_empty()} />
    {/if}
  {:catch error}
    <Banner>{connectMessage(error)}</Banner>
  {/await}
</Panel>

<style>
  li {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: center;
    gap: var(--s-2) var(--s-3);
    padding: var(--s-3) var(--s-5);
  }
  li + li {
    border-top: 1px solid var(--line);
  }
  li div {
    flex: 1 1 220px;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  p {
    font: var(--t-footnote);
    color: var(--text-muted);
  }
</style>
