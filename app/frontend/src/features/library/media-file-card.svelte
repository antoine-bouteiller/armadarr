<script lang="ts">
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import type { LibraryMediaFile } from '@/gen/armadarr/v1/library_pb'

  import { formatBytes } from './format'
  import { embeddedSubtitle, externalSubtitle, trackFlags, trackText } from './media-format'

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
  const quality = $derived(file.qualityRevision > 1 ? `${file.quality} (revision ${file.qualityRevision})` : file.quality)
</script>

<section aria-label="Media" class={['card', variant]}>
  <dl class="kv">
    <dt>File</dt>
    <dd class="mono">{name}</dd>
    <dt>Size</dt>
    <dd>{formatBytes(file.sizeBytes)}</dd>
    <dt>Quality</dt>
    <dd>{quality}</dd>
    {#if file.releaseGroup !== ''}
      <dt>Release group</dt>
      <dd>{file.releaseGroup}</dd>
    {/if}
    {#if file.edition !== ''}
      <dt>Edition</dt>
      <dd>{file.edition}</dd>
    {/if}
    {#if info !== undefined}
      <dt>Container</dt>
      <dd>{info.container}</dd>
    {/if}
  </dl>

  <h3 class="head">Video and audio</h3>
  {#if info === undefined}
    <p class="none">Track information unavailable.</p>
  {:else if tracks.length === 0}
    <p class="none">No video or audio tracks.</p>
  {:else}
    <ul class="rows tracks">
      {#each tracks as track (track.index)}
        <li>
          <span class="kind">{track.kind === 'video' ? 'Video' : 'Audio'}</span>
          <span class="value">
            {trackText(track)}
            {#each trackFlags(track) as flag (flag)}<Tag>{flag}</Tag>{/each}
          </span>
        </li>
      {/each}
    </ul>
  {/if}

  <h3 class="head">Subtitles</h3>
  {#if subtitles.length === 0}
    <p class="none">No subtitles.</p>
  {:else}
    <ul class="rows subtitles">
      {#each subtitles as subtitle, index (index)}
        <li>
          <span class="language">{subtitle.language}</span>
          <span class="value format">
            {subtitle.format}
            {#each subtitle.flags as flag (flag)}<Tag>{flag}</Tag>{/each}
            <Tag>{subtitle.embedded ? 'Embedded' : 'External'}</Tag>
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
</style>
