<script lang="ts">
  import { clone, create } from '@bufbuild/protobuf'

  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { SelectedEpisodeNamingSchema, SelectedMediaNamingSchema } from '@/gen/armadarr/v1/profiles_pb'
  import type { GuideKind, SelectedMediaNaming } from '@/gen/armadarr/v1/profiles_pb'

  import { namingPreview } from './naming-preview'

  interface Props {
    guide: GuideKind
    kind: 'movie' | 'series'
    onchange: (next: SelectedMediaNaming) => void
    selection?: SelectedMediaNaming
  }

  const { guide, kind, onchange, selection }: Props = $props()

  const movies = [{ id: 'movie', label: 'Movie files' }] as const
  const series = [
    { id: 'season', label: 'Season folders' },
    { episode: 'standard', id: 'episodes.standard', label: 'Standard episodes' },
    { episode: 'daily', id: 'episodes.daily', label: 'Daily episodes' },
    { episode: 'anime', id: 'episodes.anime', label: 'Anime episodes' },
  ] as const
  type Slot = (typeof movies)[number] | (typeof series)[number]
  const slots = $derived(kind === 'movie' ? movies : series)

  const picked = (slot: Slot) => {
    const key = 'episode' in slot ? selection?.episodes?.[slot.episode] : selection?.[slot.id]
    return key || (slot.id === 'movie' ? 'standard' : 'default')
  }

  const select = (slot: Slot, key: string) => {
    if (!guide.naming[slot.id]?.templates[key]) {
      return
    }
    const next = selection === undefined ? create(SelectedMediaNamingSchema) : clone(SelectedMediaNamingSchema, selection)
    if ('episode' in slot) {
      next.episodes ??= create(SelectedEpisodeNamingSchema)
      next.episodes[slot.episode] = key
    } else {
      next[slot.id] = key
    }
    onchange(next)
  }
</script>

<Panel title="Naming">
  <div class="slots">
    <p class="hint">Choose guide templates for new imports. Existing names stay unchanged.</p>
    {#each slots as slot (slot.id)}
      {@const templates = guide.naming[slot.id]?.templates ?? {}}
      {@const key = picked(slot)}
      {@const template = Object.hasOwn(templates, key) ? templates[key] : undefined}
      {@const preview = template ? namingPreview(template, slot.id) : undefined}
      <div class="slot">
        <SelectField
          label={slot.label}
          options={[
            ...(template ? [] : [{ label: `${key} (no longer in the guide)`, value: key }]),
            ...Object.keys(templates)
              .filter((value) => templates[value])
              .sort()
              .map((value) => ({ label: value, value })),
          ]}
          bind:value={() => picked(slot), (value) => select(slot, value)}
        />
        <p class="hint" aria-live="polite">
          {#if preview !== undefined}
            Example: <code>{preview}</code>
          {:else if template}
            No preview is available for this template.
          {:else}
            This key is missing from the guide. Choose another template to use this slot.
          {/if}
        </p>
      </div>
    {/each}
  </div>
</Panel>

<style>
  .slots {
    display: grid;
    gap: var(--s-4);
    padding: var(--s-4) var(--s-5) var(--s-5);
  }

  .slot {
    display: grid;
    gap: var(--s-2);
  }

  .hint {
    margin: 0;
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  code {
    color: var(--text);
    overflow-wrap: anywhere;
  }
</style>
