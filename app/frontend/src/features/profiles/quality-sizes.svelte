<script lang="ts">
  import { create } from '@bufbuild/protobuf'
  import { untrack } from 'svelte'

  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { SelectedQualityDefinitionSchema } from '@/gen/armadarr/v1/profiles_pb'
  import type { GuideKind, SelectedQualityDefinition } from '@/gen/armadarr/v1/profiles_pb'
  import { m } from '@/lib/paraglide/messages'

  import { overrideText, parseRatio, parseSize, putSize } from './size-input'
  import type { SizeField } from './size-input'

  interface Props {
    guide: GuideKind
    /** Whether a field holds text that is not a size. The selection never carries it. */
    invalid?: boolean
    onchange: (next: SelectedQualityDefinition | undefined) => void
    /** The chosen preset and its overrides, or none. */
    definition?: SelectedQualityDefinition
  }

  // The fields keep what was typed, which may not be a size yet. Whoever shows another selection recreates this component.
  let { definition, guide, invalid = $bindable(false), onchange }: Props = $props()

  const fields = ['min', 'preferred', 'max'] as const

  const cell = (name: string, field: SizeField) => `${field}/${name}`

  const cellLabel = (name: string, field: SizeField) => {
    switch (field) {
      case 'min': {
        return m.profiles_sizes_cell_min({ name })
      }
      case 'preferred': {
        return m.profiles_sizes_cell_preferred({ name })
      }
      default: {
        return m.profiles_sizes_cell_max({ name })
      }
    }
  }

  const initial = untrack(() => definition)
  let ratioText = $state(initial?.preferredRatio === undefined ? '' : String(initial.preferredRatio))
  let cells = $state<Record<string, string>>(
    Object.fromEntries(
      initial?.qualities.flatMap((quality) => fields.map((field) => [cell(quality.name, field), overrideText(quality, field)])) ?? []
    )
  )

  const preset = $derived(guide.presets.find((candidate) => candidate.type === definition?.type))
  const ratio = $derived(parseRatio(ratioText))
  const hasRatio = $derived(ratio.ok && ratio.value !== undefined)
  // A ratio sets every preferred size, so its fields are not read. Without a preset nothing on the panel is read but the preset.
  const inUse = (field: SizeField) => preset !== undefined && !(field === 'preferred' && hasRatio)
  const badCell = (name: string, field: SizeField) => inUse(field) && !parseSize(field, cells[cell(name, field)] ?? '').ok
  const hasBadCell = $derived(
    Object.entries(cells).some(([key, text]) => {
      const field = key.slice(0, key.indexOf('/')) as SizeField
      return inUse(field) && !parseSize(field, text).ok
    })
  )
  const badRatio = $derived(definition !== undefined && !ratio.ok)

  $effect.pre(() => {
    invalid = hasBadCell || badRatio
  })

  const selectPreset = (type: string) => {
    cells = {}
    onchange(type === '' ? undefined : create(SelectedQualityDefinitionSchema, { preferredRatio: ratio.ok ? ratio.value : undefined, type }))
  }

  const setRatio = (text: string) => {
    ratioText = text
    const parsed = parseRatio(text)
    if (parsed.ok && definition !== undefined) {
      onchange(create(SelectedQualityDefinitionSchema, { ...definition, preferredRatio: parsed.value }))
    }
  }

  const setSize = (name: string, field: SizeField, text: string) => {
    cells[cell(name, field)] = text
    const parsed = parseSize(field, text)
    if (parsed.ok && definition !== undefined) {
      onchange(putSize(definition, name, field, parsed.value))
    }
  }
</script>

<Panel title={m.profiles_sizes_title()}>
  <div class="tools">
    <SelectField
      label={m.profiles_sizes_preset()}
      options={[
        { label: m.profiles_sizes_preset_none(), value: '' },
        ...guide.presets.map((candidate) => ({ label: candidate.entry?.name || candidate.type, value: candidate.type })),
      ]}
      bind:value={() => definition?.type ?? '', selectPreset}
    />
    <TextField
      error={badRatio ? m.profiles_sizes_ratio_error() : undefined}
      label={m.profiles_sizes_ratio()}
      placeholder={m.profiles_off()}
      bind:value={() => ratioText, setRatio}
      {...definition === undefined ? { disabled: true } : {}}
    />
  </div>
  {#if preset !== undefined}
    <div class="wrap">
      <table>
        <thead>
          <tr>
            <th>{m.profiles_sizes_quality()}</th>
            <th>{m.profiles_sizes_min()}</th>
            <th>{m.profiles_sizes_preferred()}</th>
            <th>
              {m.profiles_sizes_max()}
            </th>
          </tr>
        </thead>
        <tbody>
          {#each preset.qualities as quality (quality.name)}
            <tr>
              <td>{quality.name}</td>
              {#each fields as field (field)}
                <td>
                  <input
                    aria-invalid={badCell(quality.name, field) ? true : undefined}
                    aria-label={cellLabel(quality.name, field)}
                    autocomplete="off"
                    class="cell"
                    disabled={field === 'preferred' && hasRatio}
                    oninput={(event) => setSize(quality.name, field, event.currentTarget.value)}
                    placeholder={field === 'preferred' && hasRatio ? m.profiles_sizes_ratio_placeholder() : String(quality[field])}
                    type="text"
                    value={cells[cell(quality.name, field)] ?? ''}
                  />
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
  <p class={['hint', { error: hasBadCell }]}>
    {#if preset === undefined}
      {m.profiles_sizes_no_preset()}
    {:else if hasBadCell}
      {m.profiles_sizes_invalid()}
    {:else}
      {m.profiles_sizes_unit()}
    {/if}
  </p>
</Panel>

<style>
  .tools {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s-4);
    padding: var(--s-4) var(--s-5);
  }

  .tools > :global(*) {
    width: 220px;
  }

  .wrap {
    overflow-x: auto;
    border-top: 1px solid var(--line);
  }

  table {
    width: 100%;
    border-collapse: collapse;
  }

  th,
  td {
    padding: var(--s-2) var(--s-3);
    text-align: right;
  }

  th {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  th:first-child,
  td:first-child {
    width: 100%;
    padding-left: var(--s-5);
    text-align: left;
  }

  td:last-child,
  th:last-child {
    padding-right: var(--s-5);
  }

  tbody tr:not(:last-child) td {
    border-bottom: 1px solid var(--line);
  }

  .cell {
    width: 104px;
    height: 32px;
    padding: 0 var(--s-3);
    border: 1px solid var(--line);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    color: var(--text);
    text-align: right;
  }

  .cell::placeholder {
    color: var(--text-faint);
  }

  .cell:disabled {
    cursor: not-allowed;
    opacity: 0.6;
  }

  .cell[aria-invalid='true'] {
    border-color: var(--fail);
  }

  .hint {
    padding: var(--s-3) var(--s-5) var(--s-4);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .hint.error {
    color: var(--fail);
  }

  @media (max-width: 640px) {
    .tools > :global(*) {
      width: 100%;
    }

    /* Each quality's name takes its own line above its three sizes, so the sizes fit a phone. */
    table,
    thead,
    tbody {
      display: block;
    }

    tr {
      display: grid;
      grid-template-columns: repeat(3, minmax(0, 1fr));
      gap: var(--s-2) var(--s-3);
      padding: var(--s-2) var(--s-5);
    }

    tbody tr:not(:last-child) {
      border-bottom: 1px solid var(--line);
    }

    tbody tr:not(:last-child) td {
      border-bottom: none;
    }

    th,
    td,
    th:first-child,
    td:first-child,
    th:last-child,
    td:last-child {
      width: auto;
      padding: 0;
    }

    th:first-child {
      display: none;
    }

    td:first-child {
      grid-column: 1 / -1;
    }

    .cell {
      width: 100%;
    }
  }
</style>
