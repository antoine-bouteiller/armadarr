<script lang="ts">
  import { create, equals } from '@bufbuild/protobuf'
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import SegmentedControl from '@/components/ui/actions/segmented-control/segmented-control.svelte'
  import Film from '@/components/ui/data-display/icons/film.svelte'
  import Tv from '@/components/ui/data-display/icons/tv.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import ActionBar from '@/components/ui/overlays/action-bar/action-bar.svelte'
  import { connectMessage } from '@/features/issues/connect-message'
  import { GuideKindSchema, ProfileKindSelectionSchema, ProfileMediaKind, ProfileSyncSettingsSchema } from '@/gen/armadarr/v1/profiles_pb'
  import type {
    GetGuideResponse,
    GuideKind,
    GetSyncStatusResponse,
    ProfileKindSelection,
    ProfileService,
    ProfileSyncService,
    ProfileSyncSettings,
    QualityProfileSummary,
  } from '@/gen/armadarr/v1/profiles_pb'
  import { m } from '@/lib/paraglide/messages'

  import FormatGroups from './format-groups.svelte'
  import MediaNaming from './media-naming.svelte'
  import ProfileList from './profile-list.svelte'
  import QualitySizes from './quality-sizes.svelte'
  import { kinds, normalized, putDefinition, selectionOf, withoutObsolete } from './selection'
  import type { Kind } from './selection'
  import SyncStatus from './sync-status.svelte'

  const icons = { movie: Film, series: Tv }
  const emptyGuide = create(GuideKindSchema)

  const refreshMs = 5000

  interface Props {
    profiles: Client<typeof ProfileService>
    sync: Client<typeof ProfileSyncService>
  }

  const { profiles, sync }: Props = $props()

  let status = $state.raw<GetSyncStatusResponse>()
  let statusFailure = $state<string>()
  // Kept apart from the status read, which succeeds again while the request stays refused.
  let syncFailure = $state<string>()
  let now = $state(Date.now())
  let syncing = $state(false)

  let guide = $state.raw<GetGuideResponse | 'unavailable'>()
  let synced = $state.raw<{ movie: readonly QualityProfileSummary[]; series: readonly QualityProfileSummary[] }>()
  let saved = $state.raw<ProfileSyncSettings>()
  // What the screen edits, until it is saved or discarded.
  let draft = $state.raw<ProfileSyncSettings>()
  let loadFailure = $state<string>()
  let kind = $state<Kind['value']>('movie')
  let saving = $state(false)
  // Whether a size field of each media kind holds text that is not a size.
  const invalid = $state({ movie: false, series: false })
  // Counts the selections the fields were filled from, as the size fields keep their own text.
  let revision = $state(0)
  let saveFailure = $state<string>()

  let started = 0
  let applied = 0
  let retriedGuide = false
  // Of overlapping reads, only the newest answer counts.
  const loadSelection = async () => {
    started += 1
    const mine = started
    try {
      let response: GetGuideResponse | undefined = undefined
      try {
        response = await sync.getGuide({})
      } catch (error) {
        if (ConnectError.from(error).code !== Code.Unavailable) {
          throw error
        }
      }
      if (response === undefined) {
        if (mine > applied) {
          applied = mine
          guide = 'unavailable'
          loadFailure = undefined
          // The status may have named a commit before this read ended: the guide is stored, and this read raced it.
          if (status?.guideCommit && !retriedGuide) {
            retriedGuide = true
            void loadSelection()
          }
        }
        return
      }
      const [settings, movie, series] = await Promise.all([
        saved === undefined ? sync.getSyncSettings({}) : undefined,
        profiles.listQualityProfiles({ mediaKind: ProfileMediaKind.MOVIE }),
        profiles.listQualityProfiles({ mediaKind: ProfileMediaKind.SERIES }),
      ])
      if (mine > applied) {
        applied = mine
        guide = response
        retriedGuide = false
        synced = { movie: movie.profiles, series: series.profiles }
        if (settings?.settings !== undefined && saved === undefined) {
          saved = normalized(settings.settings)
          draft = saved
        }
        loadFailure = undefined
      }
    } catch (error) {
      if (mine > applied) {
        applied = mine
        loadFailure = connectMessage(error)
      }
    }
  }

  // The selection is read again when a sync ends, as it may have stored the guide or changed the profiles.
  let lastRun: string | undefined = undefined
  const loadStatus = async () => {
    try {
      const response = await sync.getSyncStatus({})
      status = response
      now = Date.now()
      statusFailure = undefined
      const run = `${response.guideCommit}/${response.task?.finishedAt?.seconds}.${response.task?.finishedAt?.nanos}/${response.task?.failure?.id}`
      if (lastRun !== undefined && lastRun !== run) {
        void loadSelection()
      }
      lastRun = run
      // A status that names a commit while the guide reads as missing means the first read raced the download.
      if (response.guideCommit !== '' && guide === 'unavailable') {
        void loadSelection()
      }
    } catch (error) {
      statusFailure = connectMessage(error)
    }
  }

  $effect(() => {
    void loadStatus()
    void loadSelection()
    const timer = setInterval(() => void loadStatus(), refreshMs)
    return () => clearInterval(timer)
  })

  const syncNow = async () => {
    syncing = true
    syncFailure = undefined
    try {
      await sync.syncNow({})
    } catch (error) {
      syncFailure = connectMessage(error)
    } finally {
      syncing = false
    }
    await loadStatus()
  }

  // Without an index there are no selection controls, so nothing to save.
  const changed = $derived.by(() => {
    if (saved === undefined || draft === undefined || guide === undefined || guide === 'unavailable') {
      return []
    }
    const [before, after] = [saved, draft]
    return kinds.filter((each) => !equals(ProfileKindSelectionSchema, selectionOf(before, each), selectionOf(after, each)))
  })

  const edit = (each: Kind, next: ProfileKindSelection) => {
    draft = create(ProfileSyncSettingsSchema, { ...draft, [each.value]: next })
  }

  const removeObsolete = (each: Kind, guideKind: GuideKind, current: ProfileKindSelection) => {
    revision += 1
    edit(each, withoutObsolete(guideKind, current))
  }

  const discard = () => {
    revision += 1
    draft = saved
    saveFailure = undefined
  }

  const save = async () => {
    if (draft === undefined) {
      return
    }
    // Edits made while the request is on its way stay unsaved.
    const submitted = draft
    saving = true
    saveFailure = undefined
    try {
      await sync.updateSyncSettings({ settings: submitted })
      saved = submitted
      // Saving requests a sync.
      void loadStatus()
    } catch (error) {
      saveFailure = connectMessage(error)
      // A refusal for a profile that titles use means the counts shown are out of date.
      if (ConnectError.from(error).code === Code.FailedPrecondition) {
        void loadSelection()
      }
    } finally {
      saving = false
    }
  }
</script>

<div class="profiles">
  <SyncStatus error={syncFailure ?? statusFailure} {now} onsync={syncNow} {status} {syncing} />
  {#if loadFailure !== undefined}
    <div class="notice">
      <Banner>
        <p><b>{m.profiles_guide_load_failed()}</b></p>
        <p>{loadFailure}</p>
      </Banner>
      <span class="retry"><Button onclick={loadSelection}>{m.profiles_try_again()}</Button></span>
    </div>
  {:else if guide === undefined}
    <div aria-busy="true" class="notice"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else if guide === 'unavailable'}
    <EmptyState title={m.profiles_guide_missing_title()}>{m.profiles_guide_missing_body()}</EmptyState>
  {:else if draft !== undefined && synced !== undefined}
    <SegmentedControl
      aria-label={m.profiles_media_kind()}
      options={kinds.map((each) => ({ icon: icons[each.value], label: each.label, value: each.value }))}
      bind:value={kind}
    />
    {#if saveFailure !== undefined}
      <Banner>
        <p><b>{m.profiles_save_failed()}</b></p>
        <p>{saveFailure}</p>
      </Banner>
    {/if}
    {#each kinds as each (each.value)}
      {@const guideKind = guide[each.value] ?? emptyGuide}
      {@const current = selectionOf(draft, each)}
      <div class="kind" hidden={kind !== each.value}>
        {#if !equals(ProfileKindSelectionSchema, current, withoutObsolete(guideKind, current))}
          <div class="notice">
            <Banner>
              <p><b>{m.profiles_choices_obsolete()}</b></p>
            </Banner>
            <span class="retry"><Button onclick={() => removeObsolete(each, guideKind, current)}>{m.profiles_remove_unavailable()}</Button></span>
          </div>
        {/if}
        <ProfileList
          client={profiles}
          guide={guide[each.value] ?? emptyGuide}
          kind={each}
          onchange={(next) => edit(each, next)}
          selection={selectionOf(draft, each)}
          synced={synced[each.value]}
        />
        <FormatGroups guide={guide[each.value] ?? emptyGuide} onchange={(next) => edit(each, next)} selection={selectionOf(draft, each)} />
        {#key revision}
          <QualitySizes
            definition={selectionOf(draft, each).qualityDefinition}
            guide={guide[each.value] ?? emptyGuide}
            onchange={(next) => edit(each, putDefinition(selectionOf(draft!, each), next))}
            bind:invalid={invalid[each.value]}
          />
        {/key}
        <MediaNaming
          guide={guideKind}
          kind={each.value}
          onchange={(next) => edit(each, create(ProfileKindSelectionSchema, { ...current, mediaNaming: next }))}
          selection={current.mediaNaming}
        />
      </div>
    {/each}
  {/if}
</div>

<ActionBar
  aria-label={m.profiles_unsaved_label()}
  label={changed.length === 2 ? m.profiles_unsaved_both() : m.profiles_unsaved_one({ kind: changed[0]?.many ?? '' })}
  visible={changed.length > 0}
>
  <Button onclick={discard} size="sm" variant="ghost">{m.profiles_discard()}</Button>
  <Button disabled={saving || invalid.movie || invalid.series} onclick={save} size="sm" variant="primary">{m.common_save()}</Button>
</ActionBar>

<style>
  .profiles {
    display: grid;
    gap: var(--s-5);
    min-width: 0;
    padding-bottom: var(--s-12);
  }

  .kind {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s-5);
    min-width: 0;
  }

  .kind[hidden] {
    display: none;
  }

  .notice {
    display: grid;
    gap: var(--s-3);
  }

  .retry {
    justify-self: start;
  }
</style>
