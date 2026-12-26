<script lang="ts">
  import Chevron from '@/components/ui/data-display/icons/chevron-right.svelte'
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import Checkbox from '@/components/ui/forms/checkbox/checkbox.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { GuideKind, ProfileKindSelection } from '@/gen/armadarr/v1/profiles_pb'
  import { m } from '@/lib/paraglide/messages'

  import { applicableGroups, isFormatSynced, isGroupOn, isSelectAll, setAllFormats, setFormat, setGroupOn } from './selection'

  interface Props {
    guide: GuideKind
    onchange: (next: ProfileKindSelection) => void
    selection: ProfileKindSelection
  }

  const { guide, onchange, selection }: Props = $props()

  let expanded = $state<string[]>([])

  const groups = $derived(applicableGroups(guide, selection))
  const showApplies = $derived(selection.qualityProfiles.length > 1)
  const nameOf = (entries: GuideKind['formats'], trashId: string) => entries.find((entry) => entry.trashId === trashId)?.name ?? trashId

  const toggle = (id: string) => {
    expanded = expanded.includes(id) ? expanded.filter((existing) => existing !== id) : [...expanded, id]
  }
</script>

<Panel title={m.profiles_formats_title()}>
  {#if groups.length === 0}
    <p class="none">{m.profiles_formats_none()}</p>
  {:else}
    <ul>
      {#each groups as group (group.entry?.trashId)}
        {@const id = group.entry?.trashId ?? ''}
        {@const name = group.entry?.name ?? id}
        {@const on = isGroupOn(group, selection)}
        {@const count = group.formats.filter((format) => isFormatSynced(group, format, selection)).length}
        {@const open = expanded.includes(id)}
        {@const applies = guide.profiles.filter(
          (profile) =>
            group.profileIds.includes(profile.trashId) && selection.qualityProfiles.some((selected) => selected.trashId === profile.trashId)
        )}
        <li class={['group', { off: !on }]}>
          <div class="head">
            <Checkbox
              aria-label={m.profiles_formats_sync_group({ name })}
              bind:checked={() => on, (checked) => onchange(setGroupOn(selection, group, checked))}
            />
            <button aria-controls="body-{id}" aria-expanded={open} class="toggle" onclick={() => toggle(id)} type="button">
              <span class="title">
                <b>{name}</b>
                {#if group.default || showApplies}
                  <span class="tags">
                    {#if group.default}
                      <span class="accent"><Tag>{m.profiles_formats_default()}</Tag></span>
                    {/if}
                    {#if showApplies}
                      {#each applies as profile (profile.trashId)}<Tag>{profile.name}</Tag>{/each}
                    {/if}
                  </span>
                {/if}
              </span>
              <span class="count">
                {#if on}
                  <span class="long">{m.profiles_formats_count({ count, total: group.formats.length })}</span>
                  <span class="short">{count}/{group.formats.length}</span>
                {:else}
                  {group.default ? m.profiles_formats_skipped() : m.profiles_off()}
                {/if}
              </span>
              <span class={['chevron', { open }]}><Chevron size="sm" /></span>
            </button>
          </div>
          <div class="body" hidden={!open} id="body-{id}">
            <label class="format">
              <Checkbox
                bind:checked={() => isSelectAll(group, selection), (checked) => onchange(setAllFormats(selection, group, checked))}
                disabled={!on}
              />
              {m.profiles_formats_all()}
            </label>
            <ul class="formats">
              {#each group.formats as format (format.trashId)}
                <li>
                  <label class="format">
                    <Checkbox
                      bind:checked={
                        () => isFormatSynced(group, format, selection), (checked) => onchange(setFormat(selection, group, format, checked))
                      }
                      disabled={!on || format.required}
                    />
                    {nameOf(guide.formats, format.trashId)}
                    {#if format.required}<Tag>{m.profiles_required()}</Tag>{/if}
                  </label>
                </li>
              {/each}
            </ul>
          </div>
        </li>
      {/each}
    </ul>
  {/if}
</Panel>

<style>
  .none {
    padding: var(--s-3) var(--s-5) var(--s-5);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .group:not(:first-child) {
    border-top: 1px solid var(--line);
  }

  .head {
    display: flex;
    align-items: center;
    gap: var(--s-3);
    padding: 0 var(--s-5);
  }

  .toggle {
    display: flex;
    flex: 1;
    align-items: center;
    gap: var(--s-3);
    min-width: 0;
    min-height: 56px;
    padding: var(--s-3) 0;
    text-align: left;
  }

  .title {
    flex: 1;
    min-width: 0;
  }

  b {
    display: block;
    font: var(--t-subhead);
    font-weight: 600;
  }

  .off b {
    color: var(--text-muted);
  }

  .accent :global(.tag) {
    background: var(--accent-soft);
    color: var(--accent-text);
  }

  .tags {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s-1);
    margin-top: 4px;
  }

  .count {
    color: var(--text-muted);
    font: var(--t-footnote);
    white-space: nowrap;
  }

  .short {
    display: none;
  }

  .chevron {
    display: grid;
    color: var(--text-faint);
    transition: transform var(--dur-fast) var(--ease-out);
  }

  .chevron.open {
    transform: rotate(90deg);
  }

  .body {
    display: grid;
    gap: var(--s-2);
    padding: 0 var(--s-5) var(--s-4) calc(var(--s-5) + 16px + var(--s-3));
  }

  .body[hidden] {
    display: none;
  }

  .formats {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(210px, 1fr));
    gap: 0 var(--s-4);
  }

  .format {
    display: flex;
    align-items: center;
    gap: var(--s-2);
    min-height: 30px;
    font: var(--t-subhead);
    cursor: pointer;
  }

  .format:has(:global(:disabled)) {
    color: var(--text-muted);
    cursor: default;
  }

  @media (max-width: 640px) {
    .body {
      padding-left: var(--s-5);
    }

    .long {
      display: none;
    }

    .short {
      display: inline;
    }
  }
</style>
