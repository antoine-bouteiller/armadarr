<script lang="ts" module>
  export interface RequestSelection {
    qualityProfileId: number
    rootFolderId: number
    seasons: number[]
  }
</script>

<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import { untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Checkbox from '@/components/ui/forms/checkbox/checkbox.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import { seasonName } from '@/features/library/format'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import type { LibrarySettingsService } from '@/gen/armadarr/v1/library_pb'
  import type { ProfileService } from '@/gen/armadarr/v1/profiles_pb'
  import { TitleSeasonState } from '@/gen/armadarr/v1/requests_pb'
  import type { TitlePlacement, TitleSeason, TitleView } from '@/gen/armadarr/v1/requests_pb'
  import { m } from '@/lib/paraglide/messages'

  import PlacementFields from './placement-fields.svelte'
  import { isWanted, orderedSeasons } from './request-action'

  interface Props {
    /** The request is approved when it is submitted, as on the private surface. */
    approved: boolean
    inFlight?: readonly number[]
    onclose: () => void
    /** Resolves to the failure message, or nothing once the request was filed. */
    onsubmit: (selection: RequestSelection) => Promise<string | undefined>
    /** Where the title goes unless the admin chooses otherwise. Set only for a title outside the library on the private surface. */
    placement?: TitlePlacement
    profiles: Client<typeof ProfileService>
    settings: Client<typeof LibrarySettingsService>
    title: TitleView
  }

  const { approved, inFlight, onclose, onsubmit, placement, profiles, settings, title }: Props = $props()

  const series = $derived(title.kind === LibraryMediaKind.SERIES)
  const more = $derived(title.seasons.some(isWanted))
  const picked = new SvelteSet<number>()
  const locked = (season: TitleSeason) => isWanted(season) || inFlight?.includes(season.number) === true
  const selection = $derived(
    title.seasons
      .filter((season) => !locked(season) && picked.has(season.number))
      .map((season) => season.number)
      .toSorted((first, second) => first - second)
  )
  const canSubmit = $derived(inFlight === undefined && (!series || selection.length > 0))

  let open = $state(true)
  let error = $state<string>()
  // The dialog opens with the defaults. The admin's choices stay when the page reads the title again.
  let rootFolder = $state(untrack(() => String(placement?.rootFolderId ?? 0)))
  let profile = $state(untrack(() => String(placement?.qualityProfileId ?? 0)))

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const describe = (season: TitleSeason) => {
    if (season.state === TitleSeasonState.SELECTED) {
      return m.title_season_already_wanted()
    }
    if (season.state === TitleSeasonState.REQUESTED) {
      return m.title_season_already_requested()
    }
    return season.episodeCount > 0 ? m.library_episode_count({ count: season.episodeCount }) : m.library_no_episodes_announced()
  }

  const toggle = (number: number, checked: boolean) => {
    if (checked) {
      picked.add(number)
    } else {
      picked.delete(number)
    }
  }

  const submit = async () => {
    if (!canSubmit) {
      return
    }
    error = await onsubmit({
      qualityProfileId: Number(profile),
      rootFolderId: Number(rootFolder),
      seasons: selection,
    })
    if (error === undefined) {
      open = false
    }
  }
</script>

<Dialog title={more ? m.title_request_more_of({ title: title.name }) : m.title_request_named({ title: title.name })} bind:open>
  {#if series}
    <div aria-label={m.library_seasons()} class="seasons" role="group">
      {#each orderedSeasons(title.seasons) as season (season.number)}
        <label class={['season', { locked: locked(season) }]}>
          <Checkbox
            bind:checked={() => locked(season) || picked.has(season.number), (checked) => toggle(season.number, checked)}
            disabled={locked(season)}
          />
          <span>
            <b>{seasonName(season.number)}</b>
            <span class="description">{describe(season)}</span>
          </span>
        </label>
      {/each}
    </div>
    <p class="note">{m.library_wanted_season_hint()}</p>
  {/if}
  <p class="note">{approved ? m.title_request_note_approved() : m.title_request_note_waiting()}</p>
  {#if placement !== undefined}
    <PlacementFields kind={title.kind} {profiles} {settings} bind:profile bind:rootFolder />
  {/if}
  {#if error !== undefined}<p class="error" role="alert">{error}</p>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={!canSubmit} onclick={submit} variant="primary"
      >{series && selection.length > 0 ? m.title_request_seasons({ count: selection.length }) : m.title_request()}</Button
    >
  {/snippet}
</Dialog>

<style>
  .seasons {
    display: grid;
    gap: var(--s-1);
    max-height: 248px;
    overflow-y: auto;
  }

  .season {
    display: flex;
    gap: var(--s-3);
    align-items: flex-start;
    padding: var(--s-3);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    cursor: pointer;
  }

  .season:has(:checked) {
    background: var(--accent-soft);
  }

  .season.locked {
    background: var(--surface-2);
    color: var(--text-muted);
    cursor: default;
  }

  .season :global(.checkbox) {
    margin-top: 2px;
  }

  b {
    display: block;
    font: var(--t-subhead);
    font-weight: 600;
  }

  .description {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .note {
    margin-top: var(--s-3);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .error {
    margin-top: var(--s-3);
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }
</style>
