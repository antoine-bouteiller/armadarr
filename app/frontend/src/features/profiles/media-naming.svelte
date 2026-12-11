<script lang="ts">
  import { clone, create } from '@bufbuild/protobuf'

  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { SelectedEpisodeNamingSchema, SelectedMediaNamingSchema } from '@/gen/armadarr/v1/profiles_pb'
  import type { GuideKind, SelectedMediaNaming } from '@/gen/armadarr/v1/profiles_pb'
  import { m } from '@/lib/paraglide/messages'

  import { namingPreview } from './naming-preview'

  interface Props {
    guide: GuideKind
    kind: 'movie' | 'series'
    onchange: (next: SelectedMediaNaming) => void
    selection?: SelectedMediaNaming
  }

  const { guide, kind, onchange, selection }: Props = $props()

  const movies = [{ id: 'movie' }] as const
  const series = [
    { id: 'season' },
    { episode: 'standard', id: 'episodes.standard' },
    { episode: 'daily', id: 'episodes.daily' },
    { episode: 'anime', id: 'episodes.anime' },
  ] as const
  type Slot = (typeof movies)[number] | (typeof series)[number]

  const labelOf = (slot: Slot) => {
    switch (slot.id) {
      case 'movie': {
        return m.profiles_naming_movie_files()
      }
      case 'season': {
        return m.profiles_naming_season_folders()
      }
      case 'episodes.standard': {
        return m.profiles_naming_standard_episodes()
      }
      case 'episodes.daily': {
        return m.profiles_naming_daily_episodes()
      }
      default: {
        return m.profiles_naming_anime_episodes()
      }
    }
  }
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

<Panel title={m.profiles_naming_title()}>
  <div class="slots">
    <p class="hint">{m.profiles_naming_hint()}</p>
    {#each slots as slot (slot.id)}
      {@const templates = guide.naming[slot.id]?.templates ?? {}}
      {@const key = picked(slot)}
      {@const template = Object.hasOwn(templates, key) ? templates[key] : undefined}
      {@const preview = template ? namingPreview(template, slot.id) : undefined}
      <div class="slot">
        <SelectField
          label={labelOf(slot)}
          options={[
            ...(template ? [] : [{ label: m.profiles_naming_missing_option({ key }), value: key }]),
            ...Object.keys(templates)
              .filter((value) => templates[value])
              .sort()
              .map((value) => ({ label: value, value })),
          ]}
          bind:value={() => picked(slot), (value) => select(slot, value)}
        />
        <p class="hint" aria-live="polite">
          {#if preview !== undefined}
            {m.profiles_naming_example()} <code>{preview}</code>
          {:else if template}
            {m.profiles_naming_no_preview()}
          {:else}
            {m.profiles_naming_missing_key()}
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
