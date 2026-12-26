<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Add from '@/components/ui/data-display/icons/add.svelte'
  import Sliders from '@/components/ui/data-display/icons/sliders.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { GuideKind, ProfileKindSelection, ProfileService, QualityProfileSummary, SelectedQualityProfile } from '@/gen/armadarr/v1/profiles_pb'
  import { m } from '@/lib/paraglide/messages'

  import ProfileDialog from './profile-dialog.svelte'
  import ProfileView from './profile-view.svelte'
  import { putProfile, removeProfile } from './selection'
  import type { Kind } from './selection'

  interface Props {
    client: Client<typeof ProfileService>
    guide: GuideKind
    kind: Kind
    onchange: (next: ProfileKindSelection) => void
    selection: ProfileKindSelection
    /** The profiles the sync has written, with the titles using each. */
    synced: readonly QualityProfileSummary[]
  }

  const { client, guide, kind, onchange, selection, synced }: Props = $props()

  let dialogOpen = $state(false)
  let editing = $state.raw<SelectedQualityProfile>()
  let viewOpen = $state(false)
  let viewed = $state.raw<QualityProfileSummary>()

  const openDialog = (profile?: SelectedQualityProfile) => {
    editing = profile
    dialogOpen = true
  }

  // The sync's profiles stay listed whether or not the selection names them: it deletes a deselected one only on its next run.
  const rows = $derived([
    ...selection.qualityProfiles.map((profile) => ({
      profile,
      summary: synced.find((candidate) => candidate.trashId === profile.trashId),
      trashId: profile.trashId,
    })),
    ...synced
      .filter((summary) => !selection.qualityProfiles.some((profile) => profile.trashId === summary.trashId))
      .map((summary) => ({ profile: undefined, summary, trashId: summary.trashId })),
  ])

  const candidates = $derived(guide.profiles.filter((entry) => !selection.qualityProfiles.some((profile) => profile.trashId === entry.trashId)))
  const nameOf = (trashId: string) =>
    synced.find((profile) => profile.trashId === trashId)?.name ?? guide.profiles.find((entry) => entry.trashId === trashId)?.name ?? trashId

  const upgradesOf = (allowed: boolean | undefined) => {
    if (allowed === undefined) {
      return undefined
    }
    return allowed ? m.profiles_override_upgrades_on() : m.profiles_override_upgrades_off()
  }

  // Only the overrides, as the guide's values are not part of the index.
  const overridesOf = (profile: SelectedQualityProfile) =>
    [
      profile.minFormatScore === undefined ? undefined : m.profiles_override_min({ value: profile.minFormatScore }),
      profile.cutoffFormatScore === undefined ? undefined : m.profiles_override_cutoff({ value: profile.cutoffFormatScore }),
      profile.minUpgradeFormatScore === undefined ? undefined : m.profiles_override_step({ value: profile.minUpgradeFormatScore }),
      upgradesOf(profile.upgradeAllowed),
    ].filter((text) => text !== undefined)

  const titlesOf = (count: number) => (kind.value === 'movie' ? m.profiles_movie_count({ count }) : m.profiles_series_count({ count }))
</script>

<Panel title={m.profiles_list_title()}>
  {#snippet actions()}
    {#if rows.length > 0}
      <Button onclick={() => openDialog()} size="sm"><Add size="sm" />{m.profiles_list_add()}</Button>
    {/if}
  {/snippet}
  {#if rows.length === 0}
    <EmptyState title={m.profiles_list_empty_title({ kinds: kind.many })}>
      {#snippet icon()}<Sliders />{/snippet}
      {m.profiles_list_empty_body({ kinds: kind.many })}
      {#snippet action()}
        <Button onclick={() => openDialog()} variant="primary"><Add size="sm" />{m.profiles_list_add()}</Button>
      {/snippet}
    </EmptyState>
  {:else}
    <ul class="list">
      {#each rows as { profile, summary, trashId } (trashId)}
        {@const name = summary?.name ?? nameOf(trashId)}
        {@const used = Number(summary?.titleCount ?? 0n)}
        {@const overrides = profile === undefined ? [] : overridesOf(profile)}
        <li class="row">
          <span class="icon"><Sliders size="sm" /></span>
          <div class="identity">
            <p class="name">
              <button
                class="name-button"
                disabled={summary === undefined}
                onclick={() => {
                  viewed = summary
                  viewOpen = true
                }}
                type="button"
              >
                {name}
              </button>
              {#if summary === undefined}<Tag>{m.profiles_not_synced()}</Tag>{/if}
              {#if profile === undefined}<Tag>{m.profiles_not_in_selection()}</Tag>{/if}
            </p>
            <p class="detail">
              {#if profile === undefined}
                {m.profiles_list_stays()}
              {:else}
                {overrides.length > 0 ? overrides.join(' · ') : m.profiles_list_follows_guide()}
              {/if}
            </p>
          </div>
          <span class="used">{used > 0 ? m.profiles_used_by({ titles: titlesOf(used) }) : m.profiles_not_used()}</span>
          {#if profile !== undefined}
            <Button aria-label={m.profiles_edit_named({ name })} onclick={() => openDialog(profile)} size="sm">{m.common_edit()}</Button>
            <Button
              aria-label={m.profiles_remove_named({ name })}
              disabled={used > 0}
              onclick={() => onchange(removeProfile(guide, selection, trashId))}
              size="icon"
              title={used > 0 ? m.profiles_used_by_blocked({ titles: titlesOf(used) }) : m.common_remove()}
              variant="ghost"
            >
              <Trash size="sm" />
            </Button>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</Panel>

<ProfileView {client} id={viewed?.id} name={viewed?.name ?? ''} bind:open={viewOpen} />

<ProfileDialog
  {candidates}
  {editing}
  name={editing === undefined ? undefined : nameOf(editing.trashId)}
  onsubmit={(profile) => onchange(putProfile(selection, profile))}
  bind:open={dialogOpen}
/>

<style>
  .list {
    container-type: inline-size;
  }

  .row {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) auto auto auto;
    align-items: center;
    gap: var(--s-3) var(--s-4);
    padding: var(--s-4) var(--s-5);
  }

  .row:not(:first-child) {
    border-top: 1px solid var(--line);
  }

  .icon {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: 9px;
    background: var(--accent-soft);
    color: var(--accent-text);
  }

  .name {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2);
  }

  .name-button {
    font: var(--t-subhead);
    font-weight: 600;
    text-align: left;
  }

  .name-button:not(:disabled):hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .name-button:disabled {
    opacity: 1;
    cursor: default;
  }

  .detail,
  .used {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .detail {
    margin-top: 2px;
  }

  .used {
    white-space: nowrap;
  }

  @container (max-width: 560px) {
    .row {
      grid-template-columns: 32px minmax(0, 1fr) auto auto;
      align-items: start;
    }

    .used {
      grid-column: 2;
      grid-row: 2;
    }
  }
</style>
