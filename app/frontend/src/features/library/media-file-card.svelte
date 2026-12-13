<script lang="ts">
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import type { LibraryMediaFile } from '@/gen/armadarr/v1/library_pb'
  import { m } from '@/lib/paraglide/messages'

  import { formatBytes } from './format'
  import { embeddedSubtitle, externalSubtitle, trackFlags, trackText } from './media-format'
  import ScoreTooltip from './score-tooltip.svelte'

  interface Props {
    file: LibraryMediaFile
    /** A movie's card is a panel. An episode's card sits inside a season panel and contrasts with it. */
    variant?: 'inset' | 'panel'
  }

  const { file, variant = 'panel' }: Props = $props()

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
        <dd>{info.container}</dd>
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

  <h3 class="head">{m.library_subtitles()}</h3>
  {#if subtitles.length === 0}
    <p class="none">{m.library_no_subtitles()}</p>
  {:else}
    <ul class="rows subtitles">
      {#each subtitles as subtitle, index (index)}
        <li>
          <span class="language">{subtitle.language}</span>
          <span class="value format">
            {subtitle.format}
            {#each subtitle.flags as flag (flag)}<Tag>{flag}</Tag>{/each}
            <Tag>{subtitle.embedded ? m.library_subtitle_embedded() : m.library_subtitle_external()}</Tag>
            {#if subtitle.origin !== ''}<Tag>{subtitle.origin}</Tag>{/if}
          </span>
        </li>
      {/each}
    </ul>
  {/if}
</section>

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

    .subtitles li {
      grid-template-columns: 72px minmax(0, 1fr);
    }
  }
</style>
