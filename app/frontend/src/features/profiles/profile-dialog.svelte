<script lang="ts">
  import { create } from '@bufbuild/protobuf'

  import Button from '@/components/ui/actions/button/button.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import { SelectedQualityProfileSchema } from '@/gen/armadarr/v1/profiles_pb'
  import type { GuideEntry, SelectedQualityProfile } from '@/gen/armadarr/v1/profiles_pb'
  import { m } from '@/lib/paraglide/messages'

  import { parseScore } from './parse-score'

  interface Props {
    /** The guide profiles that can still be added. */
    candidates: readonly GuideEntry[]
    /** The selected profile to edit, or none to add one. */
    editing?: SelectedQualityProfile
    /** The name of the profile being edited. */
    name?: string
    onsubmit: (profile: SelectedQualityProfile) => void
    open?: boolean
  }

  let { candidates, editing, name, onsubmit, open = $bindable(false) }: Props = $props()

  const group = $props.id()

  let filter = $state('')
  let picked = $state('')
  let minScore = $state('')
  let cutoffScore = $state('')
  let upgradeStep = $state('')
  let upgrade = $state('')

  // Every opening starts from the stored overrides.
  $effect(() => {
    if (!open) {
      return
    }
    filter = ''
    picked = editing?.trashId ?? ''
    minScore = editing?.minFormatScore?.toString() ?? ''
    cutoffScore = editing?.cutoffFormatScore?.toString() ?? ''
    upgradeStep = editing?.minUpgradeFormatScore?.toString() ?? ''
    upgrade = editing?.upgradeAllowed === undefined ? '' : String(editing.upgradeAllowed)
  })

  const min = $derived(parseScore(minScore))
  const cutoff = $derived(parseScore(cutoffScore))
  const step = $derived(parseScore(upgradeStep))
  const valid = $derived(picked !== '' && min.ok && cutoff.ok && step.ok)
  const invalidMessage = () => m.profiles_dialog_invalid_score()

  const shown = $derived(
    candidates.filter((candidate) => `${candidate.name} ${candidate.description}`.toLowerCase().includes(filter.trim().toLowerCase()))
  )

  const submit = () => {
    if (!valid || !min.ok || !cutoff.ok || !step.ok) {
      return
    }
    onsubmit(
      create(SelectedQualityProfileSchema, {
        cutoffFormatScore: cutoff.value,
        minFormatScore: min.value,
        minUpgradeFormatScore: step.value,
        trashId: picked,
        upgradeAllowed: upgrade === '' ? undefined : upgrade === 'true',
      })
    )
    open = false
  }
</script>

<Dialog bind:open title={editing === undefined ? m.profiles_list_add() : m.profiles_edit_named({ name: name ?? editing.trashId })}>
  {#if editing === undefined}
    <div class="pick">
      <TextField autocomplete="off" label={m.profiles_dialog_filter()} bind:value={filter} />
      <div aria-label={m.profiles_dialog_group()} class="list" role="radiogroup">
        {#each shown as candidate (candidate.trashId)}
          <label class="option">
            <input name={group} type="radio" value={candidate.trashId} bind:group={picked} />
            <span>
              <b>{candidate.name}</b>
              {#if candidate.description}<span class="description">{candidate.description}</span>{/if}
            </span>
          </label>
        {:else}
          <p class="note">{filter.trim() === '' ? m.profiles_dialog_all_selected() : m.profiles_dialog_no_match()}</p>
        {/each}
      </div>
    </div>
  {/if}
  <div class="scores">
    <TextField
      autocomplete="off"
      error={min.ok ? undefined : invalidMessage()}
      label={m.profiles_view_min()}
      placeholder={m.profiles_guide()}
      bind:value={minScore}
    />
    <TextField
      autocomplete="off"
      error={cutoff.ok ? undefined : invalidMessage()}
      label={m.profiles_dialog_cutoff()}
      placeholder={m.profiles_guide()}
      bind:value={cutoffScore}
    />
    <TextField
      autocomplete="off"
      error={step.ok ? undefined : invalidMessage()}
      label={m.profiles_dialog_step()}
      placeholder={m.profiles_guide()}
      bind:value={upgradeStep}
    />
    <SelectField
      label={m.profiles_upgrades()}
      options={[
        { label: m.profiles_guide(), value: '' },
        { label: m.profiles_on(), value: 'true' },
        { label: m.profiles_off(), value: 'false' },
      ]}
      bind:value={upgrade}
    />
  </div>
  <p class="note">{m.profiles_dialog_empty_follows()}</p>
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={!valid} onclick={submit} variant="primary">{editing === undefined ? m.profiles_list_add() : m.profiles_done()}</Button>
  {/snippet}
</Dialog>

<style>
  .pick {
    display: grid;
    gap: var(--s-2);
  }

  .list {
    display: grid;
    gap: var(--s-1);
    max-height: 248px;
    overflow-y: auto;
  }

  .option {
    display: flex;
    align-items: flex-start;
    gap: var(--s-3);
    padding: var(--s-3);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    cursor: pointer;
  }

  .option:has(:checked) {
    background: var(--accent-soft);
  }

  input[type='radio'] {
    width: 16px;
    height: 16px;
    margin: 2px 0 0;
    accent-color: var(--accent);
    cursor: pointer;
  }

  b {
    display: block;
    font: var(--t-subhead);
    font-weight: 600;
  }

  .description,
  .note {
    color: var(--text-muted);
    font: var(--t-footnote);
    letter-spacing: var(--t-footnote-track);
  }

  .scores {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--s-3);
  }

  @media (max-width: 640px) {
    .scores {
      grid-template-columns: 1fr;
    }
  }
</style>
