<script lang="ts">
  import { page } from '$app/state'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type { LibraryMediaFile, LibrarySubtitleFile } from '@/gen/armadarr/v1/library_pb'
  import type { SubtitlesService } from '@/gen/armadarr/v1/subtitles_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import { formatBytes } from './format'
  import { containerLabel, embeddedSubtitle, externalSubtitle, languageName, subtitleVerdict, trackFlags, trackText } from './media-format'
  import ScoreTooltip from './score-tooltip.svelte'
  import SubtitleActions from './subtitle-actions.svelte'
  import { mediaTarget } from './title-id'

  interface Props {
    allowSubtitleActions?: boolean
    client: Client<typeof SubtitlesService>
    file: LibraryMediaFile
    onreload: () => Promise<void>
    /** A movie's card is a panel. An episode's card sits inside a season panel and contrasts with it. */
    variant?: 'inset' | 'panel'
  }

  const { allowSubtitleActions = true, client, file, onreload, variant = 'panel' }: Props = $props()
  let busy = $state(false)

  const run = async (action: () => Promise<string>) => {
    busy = true
    try {
      showToast(await action())
    } catch (error) {
      showToast(connectMessage(error), 'error')
    }
    // Re-read the title even on a stale action: wants and file identities may have changed.
    await onreload()
    busy = false
  }

  const search = (language: string) =>
    run(async () => {
      const { subtitleFiles } = await client.searchSubtitles({ mediaFileId: file.id })
      return subtitleFiles.length ? m.subtitles_downloaded({ language }) : m.subtitles_not_found({ language })
    })

  const validate = (subtitleFileId: number, language: string) =>
    run(async () => {
      const { verdict } = await client.checkSubtitle({ subtitleFileId })
      return m.subtitles_check_result({ language, verdict: subtitleVerdict(verdict) })
    })

  const review = (sidecar: LibrarySubtitleFile, accept: boolean) =>
    run(async () => {
      const language = languageName(sidecar.language)
      await client.reviewSubtitle({ accept, generation: sidecar.generation, subtitleFileId: sidecar.id })
      return accept ? m.subtitles_accepted({ language }) : m.subtitles_rejected({ language })
    })

  // Keep the exact row shown at confirmation, even if a title refresh replaces it.
  let deleting = $state.raw<LibrarySubtitleFile>()
  const confirmDelete = async () => {
    if (!deleting?.generation) {
      return
    }
    const { id: subtitleFileId, generation } = deleting
    deleting = undefined
    await run(async () => {
      await client.deleteSubtitle({ generation, subtitleFileId })
      return m.subtitles_deleted()
    })
    section?.focus({ preventScroll: true })
  }

  let section: HTMLDivElement | undefined = undefined
  const targeted = $derived(mediaTarget(page.url) === file.id)
  $effect(() => {
    if (targeted && section) {
      section.focus({ preventScroll: true })
      section.scrollIntoView({ block: 'center' })
    }
  })

  const info = $derived(file.mediaInfo)
  const tracks = $derived(info?.tracks.filter((track) => track.kind === 'video' || track.kind === 'audio') ?? [])
  const subtitles = $derived(
    [
      ...(info?.tracks.filter((track) => track.kind === 'subtitle').map(embeddedSubtitle) ?? []),
      ...file.subtitleFiles.map(externalSubtitle),
    ].toSorted((first, second) => first.language.localeCompare(second.language) || Number(second.embedded) - Number(first.embedded))
  )
  const name = $derived(file.path.slice(file.path.lastIndexOf('/') + 1))
  const quality = $derived(
    file.qualityRevision > 1 ? m.library_quality_revision({ quality: file.quality, revision: file.qualityRevision }) : file.quality
  )
</script>

<section aria-label={m.library_media()} class={['card', variant]}>
  <dl class="kv">
    <div class="wide">
      <dt>{m.library_file()}</dt>
      <dd class="mono">{name}</dd>
    </div>
    <div>
      <dt>{m.library_size()}</dt>
      <dd>{formatBytes(file.sizeBytes)}</dd>
    </div>
    <div>
      <dt>{m.library_quality()}</dt>
      <dd>{quality}</dd>
    </div>
    <div>
      <dt>{m.library_score()}</dt>
      <dd>
        <ScoreTooltip formats={file.matchedFormats} score={file.formatScore}>{file.formatScore?.toString() ?? m.library_unscored()}</ScoreTooltip>
      </dd>
    </div>
    {#if file.releaseGroup !== ''}
      <div>
        <dt>{m.library_release_group()}</dt>
        <dd>{file.releaseGroup}</dd>
      </div>
    {/if}
    {#if file.edition !== ''}
      <div>
        <dt>{m.library_edition()}</dt>
        <dd>{file.edition}</dd>
      </div>
    {/if}
    {#if info !== undefined}
      <div>
        <dt>{m.library_container()}</dt>
        <dd>{containerLabel(info.container)}</dd>
      </div>
    {/if}
  </dl>

  <h3 class="head">{m.library_video_and_audio()}</h3>
  {#if info === undefined}
    <p class="none">{m.library_track_info_unavailable()}</p>
  {:else if tracks.length === 0}
    <p class="none">{m.library_no_tracks()}</p>
  {:else}
    <ul class="rows tracks">
      {#each tracks as track (track.index)}
        <li>
          <span class="kind">{track.kind === 'video' ? m.library_kind_video() : m.library_kind_audio()}</span>
          <span class="value">
            {trackText(track)}
            {#each trackFlags(track) as flag (flag)}<Tag>{flag}</Tag>{/each}
          </span>
        </li>
      {/each}
    </ul>
  {/if}

  <div bind:this={section} tabindex="-1">
    <h3 class="head">{m.library_subtitles()}</h3>
    {#if file.transcodePending}
      <p class="none"><Status label={m.library_transcode_pending()} tone="wait" /></p>
    {/if}
    {#if subtitles.length === 0 && file.missingSubtitles.length === 0}
      {#if !file.transcodePending}<p class="none">{m.library_no_subtitles()}</p>{/if}
    {:else}
      <ul class="rows subtitles">
        {#each subtitles as subtitle, index (index)}
          {@const sidecar = subtitle.file}
          <li>
            <span class="language">{subtitle.language}</span>
            <span class="value format">
              {subtitle.format}
              {#each subtitle.flags as flag (flag)}<Tag>{flag}</Tag>{/each}
              <Tag>{subtitle.embedded ? m.library_subtitle_embedded() : m.library_subtitle_external()}</Tag>
              {#if subtitle.origin !== ''}<Tag>{subtitle.origin}</Tag>{/if}
            </span>
            {#if allowSubtitleActions && sidecar}
              <div class:review={sidecar.verdict === 'inconclusive'}>
                <SubtitleActions
                  {busy}
                  {sidecar}
                  language={subtitle.language}
                  ondelete={() => (deleting = sidecar)}
                  onreview={(accept) => review(sidecar, accept)}
                  onvalidate={() => validate(sidecar.id, subtitle.language)}
                />
              </div>
            {/if}
          </li>
        {/each}
        {#each file.missingSubtitles as want (want.language)}
          {@const language = languageName(want.language)}
          <li>
            <span class="language">{language}</span>
            <span class="value">
              <Status label={m.subtitles_missing_label()} tone="wait" />
              {#if want.forced}<Tag>{m.library_flag_forced()}</Tag>{/if}
            </span>
            {#if allowSubtitleActions}
              <Button
                aria-label={want.forced ? `${m.subtitles_search({ language })} · ${m.library_flag_forced()}` : m.subtitles_search({ language })}
                disabled={busy}
                onclick={() => search(language)}
                size="sm"
              >
                {m.common_search()}
              </Button>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </div>
</section>

<Dialog
  bind:open={
    () => allowSubtitleActions && deleting !== undefined,
    (open) => {
      if (!open) {
        deleting = undefined
      }
    }
  }
  title={m.subtitles_delete_title()}
>
  <p>{m.subtitles_delete_warning()}</p>
  <p class="mono">{deleting?.path}</p>
  {#snippet footer()}
    <Button onclick={() => (deleting = undefined)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={busy} onclick={confirmDelete} variant="danger">{m.subtitles_delete()}</Button>
  {/snippet}
</Dialog>

<style>
  .card {
    border: 1px solid var(--line);
    border-radius: var(--r-panel);
    background: var(--surface-1);
  }

  .inset {
    background: var(--surface-2);
  }

  .kv {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: var(--s-2) var(--s-5);
    padding: var(--s-4) var(--s-5);
  }

  .kv > div {
    display: contents;
  }

  dt {
    padding-top: 2px;
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  dd {
    font: var(--t-subhead);
    overflow-wrap: anywhere;
  }

  .mono {
    font-family: var(--font-mono);
    overflow-wrap: anywhere;
  }

  .head {
    padding: var(--s-3) var(--s-5) var(--s-2);
    border-top: 1px solid var(--line);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .none {
    padding: var(--s-2) var(--s-5) var(--s-4);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .rows li {
    display: grid;
    grid-template-columns: 80px minmax(0, 1fr);
    gap: var(--s-3);
    align-items: center;
    min-height: 40px;
    padding: var(--s-2) var(--s-5);
    font: var(--t-subhead);
    font-weight: 400;
  }

  .subtitles li {
    grid-template-columns: 80px minmax(0, 1fr) auto;
    min-height: 46px;
  }

  .language {
    overflow-wrap: anywhere;
  }

  .kind {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .value {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s-1) var(--s-2);
    align-items: center;
  }

  .format {
    color: var(--text-muted);
  }

  @media (max-width: 640px) {
    .kv {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: var(--s-3) var(--s-4);
      padding: var(--s-4);
    }

    .kv > div {
      display: block;
    }

    .kv > .wide {
      grid-column: 1 / -1;
    }

    dt {
      padding-top: 0;
    }

    .head,
    .none {
      padding-inline: var(--s-4);
    }

    .rows li {
      padding-inline: var(--s-4);
    }

    .tracks li {
      grid-template-columns: minmax(0, 1fr);
      gap: 2px;
    }

    .review {
      grid-column: 1 / -1;
      justify-self: end;
    }

    .subtitles li {
      grid-template-columns: 72px minmax(0, 1fr) auto;
    }
  }
</style>
