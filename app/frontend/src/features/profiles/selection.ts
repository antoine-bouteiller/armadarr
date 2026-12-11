import { create } from '@bufbuild/protobuf'

import {
  AddedFormatGroupSchema,
  ProfileKindSelectionSchema,
  ProfileMediaKind,
  ProfileSyncSettingsSchema,
  SelectedFormatGroupsSchema,
  SelectedQualityDefinitionSchema,
  SelectedQualityProfileSchema,
} from '@/gen/armadarr/v1/profiles_pb'
import type {
  AddedFormatGroup,
  GuideGroup,
  GuideGroupFormat,
  GuideKind,
  ProfileKindSelection,
  ProfileSyncSettings,
  SelectedQualityDefinition,
  SelectedQualityProfile,
} from '@/gen/armadarr/v1/profiles_pb'
import { m } from '@/lib/paraglide/messages'

/** What differs between the media kinds on screen. */
export const kinds = [
  {
    get label() {
      return m.profiles_kind_movies()
    },
    get many() {
      return m.profiles_kind_movies_lower()
    },
    mediaKind: ProfileMediaKind.MOVIE,
    value: 'movie',
  },
  {
    get label() {
      return m.profiles_kind_series()
    },
    get many() {
      return m.profiles_kind_series_lower()
    },
    mediaKind: ProfileMediaKind.SERIES,
    value: 'series',
  },
] as const

export type Kind = (typeof kinds)[number]

const withGroupsOf = (selection: ProfileKindSelection | undefined) =>
  create(ProfileKindSelectionSchema, {
    customFormatGroups: selection?.customFormatGroups ?? create(SelectedFormatGroupsSchema),
    mediaNaming: selection?.mediaNaming,
    qualityDefinition: selection?.qualityDefinition,
    qualityProfiles: selection?.qualityProfiles,
  })

/** The stored selection with both media kinds present, so that an absent one reads as empty. */
export const normalized = (settings: ProfileSyncSettings | undefined) =>
  create(ProfileSyncSettingsSchema, { movie: withGroupsOf(settings?.movie), series: withGroupsOf(settings?.series) })

/** The selection of one media kind. */
export const selectionOf = (settings: ProfileSyncSettings, kind: Kind) => settings[kind.value] ?? withGroupsOf(undefined)

export const putDefinition = (selection: ProfileKindSelection, definition: SelectedQualityDefinition | undefined) =>
  create(ProfileKindSelectionSchema, { ...selection, qualityDefinition: definition })

const groupId = (group: GuideGroup) => group.entry?.trashId ?? ''

const skipped = (selection: ProfileKindSelection) => selection.customFormatGroups?.skip ?? []
const added = (selection: ProfileKindSelection) => selection.customFormatGroups?.add ?? []
const addedEntry = (selection: ProfileKindSelection, group: GuideGroup) => added(selection).find((entry) => entry.trashId === groupId(group))

const withGroups = (selection: ProfileKindSelection, skip: string[], add: AddedFormatGroup[]) =>
  create(ProfileKindSelectionSchema, { ...selection, customFormatGroups: create(SelectedFormatGroupsSchema, { add, skip }) })

/** The groups that include a selected profile: the only ones the sync can apply. */
export const applicableGroups = (guide: GuideKind, selection: ProfileKindSelection) => {
  const ids = new Set(selection.qualityProfiles.map((profile) => profile.trashId))
  return guide.groups.filter((group) => group.profileIds.some((id) => ids.has(id)))
}

/** A default group syncs unless skipped. Any other group syncs only when added. */
export const isGroupOn = (group: GuideGroup, selection: ProfileKindSelection) =>
  group.default ? !skipped(selection).includes(groupId(group)) : addedEntry(selection, group) !== undefined

export const isSelectAll = (group: GuideGroup, selection: ProfileKindSelection) => addedEntry(selection, group)?.selectAll === true

/** Whether the sync writes a format: required always, default unless excluded, any other only when selected. */
export const isFormatSynced = (group: GuideGroup, format: GuideGroupFormat, selection: ProfileKindSelection) => {
  if (!isGroupOn(group, selection)) {
    return false
  }
  if (format.required) {
    return true
  }
  const entry = addedEntry(selection, group)
  if (entry?.exclude.includes(format.trashId)) {
    return false
  }
  return format.default || (entry !== undefined && (entry.selectAll || entry.select.includes(format.trashId)))
}

// Writes the entry of `group` back. A default group needs one only to change its formats.
const withEntry = (selection: ProfileKindSelection, group: GuideGroup, entry: AddedFormatGroup) => {
  const inGuideOrder = (ids: string[]) => group.formats.map((format) => format.trashId).filter((id) => ids.includes(id))
  const next = create(AddedFormatGroupSchema, {
    exclude: inGuideOrder(entry.exclude),
    select: inGuideOrder(entry.select),
    selectAll: entry.selectAll,
    trashId: groupId(group),
  })
  const plain = group.default && next.exclude.length === 0 && next.select.length === 0 && !next.selectAll
  const others = added(selection).filter((existing) => existing.trashId !== next.trashId)
  return withGroups(selection, skipped(selection), plain ? others : [...others, next])
}

const entryOf = (selection: ProfileKindSelection, group: GuideGroup) =>
  addedEntry(selection, group) ?? create(AddedFormatGroupSchema, { trashId: groupId(group) })

/** Switching a group clears what was chosen inside it. */
export const setGroupOn = (selection: ProfileKindSelection, group: GuideGroup, on: boolean) => {
  const id = groupId(group)
  const skip = skipped(selection).filter((existing) => existing !== id)
  const add = added(selection).filter((existing) => existing.trashId !== id)
  if (group.default && !on) {
    skip.push(id)
  }
  if (!group.default && on) {
    add.push(create(AddedFormatGroupSchema, { trashId: id }))
  }
  return withGroups(selection, skip, add)
}

/** A required format always syncs, so it cannot change. */
export const setFormat = (selection: ProfileKindSelection, group: GuideGroup, format: GuideGroupFormat, on: boolean) => {
  if (format.required) {
    return selection
  }
  const entry = entryOf(selection, group)
  const select = entry.select.filter((id) => id !== format.trashId)
  const exclude = entry.exclude.filter((id) => id !== format.trashId)
  if (on && !format.default && !entry.selectAll) {
    select.push(format.trashId)
  }
  if (!on && (format.default || entry.selectAll)) {
    exclude.push(format.trashId)
  }
  return withEntry(selection, group, create(AddedFormatGroupSchema, { ...entry, exclude, select }))
}

/** Select all replaces the selected formats and keeps only the exclusions of default formats. */
export const setAllFormats = (selection: ProfileKindSelection, group: GuideGroup, on: boolean) => {
  const entry = entryOf(selection, group)
  const defaults = new Set(group.formats.filter((format) => format.default).map((format) => format.trashId))
  return withEntry(
    selection,
    group,
    create(AddedFormatGroupSchema, {
      ...entry,
      exclude: on ? entry.exclude : entry.exclude.filter((id) => defaults.has(id)),
      select: [],
      selectAll: on,
    })
  )
}

/**
 * Drops the choices that name something the guide no longer has: a skipped or added group, a group no selected profile includes,
 * a format of an added group that the guide no longer lists, an exclusion of a format that became required, a preset or a quality of it.
 * Every other choice stays as it is, and so do the selected profiles.
 */
export const withoutObsolete = (guide: GuideKind, selection: ProfileKindSelection) => {
  const groups = new Map(guide.groups.map((group) => [groupId(group), group]))
  const listed = new Set(guide.formats.map((entry) => entry.trashId))
  const applicable = new Set(applicableGroups(guide, selection).map(groupId))
  const add = added(selection).flatMap((entry) => {
    const group = groups.get(entry.trashId)
    if (group === undefined || !applicable.has(entry.trashId)) {
      return []
    }
    // A group can name a format whose entry left the guide, which the server refuses as an unknown id.
    const present = new Set(group.formats.map((format) => format.trashId).filter((id) => listed.has(id)))
    const required = new Set(group.formats.filter((format) => format.required).map((format) => format.trashId))
    return [
      create(AddedFormatGroupSchema, {
        ...entry,
        exclude: entry.exclude.filter((id) => present.has(id) && !required.has(id)),
        select: entry.select.filter((id) => present.has(id)),
      }),
    ]
  })
  const { qualityDefinition } = selection
  const preset = guide.presets.find((candidate) => candidate.type === qualityDefinition?.type)
  const definition =
    qualityDefinition === undefined || preset === undefined
      ? undefined
      : create(SelectedQualityDefinitionSchema, {
          ...qualityDefinition,
          qualities: qualityDefinition.qualities.filter((quality) => preset.qualities.some((guided) => guided.name === quality.name)),
        })
  return create(ProfileKindSelectionSchema, {
    ...selection,
    customFormatGroups: create(SelectedFormatGroupsSchema, { add, skip: skipped(selection).filter((id) => groups.has(id)) }),
    qualityDefinition: definition,
  })
}

/** Adds the profile, or replaces its overrides when already selected. */
export const putProfile = (selection: ProfileKindSelection, profile: SelectedQualityProfile) => {
  const exists = selection.qualityProfiles.some((existing) => existing.trashId === profile.trashId)
  const profiles = exists
    ? selection.qualityProfiles.map((existing) => (existing.trashId === profile.trashId ? profile : existing))
    : [...selection.qualityProfiles, create(SelectedQualityProfileSchema, profile)]
  return create(ProfileKindSelectionSchema, { ...selection, qualityProfiles: profiles })
}

/**
 * The sync refuses an added group no selected profile includes, so those entries leave with the profile.
 * A skip is valid without one and stays, so that a profile added later keeps the group skipped.
 */
export const removeProfile = (guide: GuideKind, selection: ProfileKindSelection, trashId: string) => {
  const remaining = create(ProfileKindSelectionSchema, {
    ...selection,
    qualityProfiles: selection.qualityProfiles.filter((profile) => profile.trashId !== trashId),
  })
  const applicable = new Set(applicableGroups(guide, remaining).map(groupId))
  return withGroups(
    remaining,
    skipped(remaining),
    added(remaining).filter((entry) => applicable.has(entry.trashId))
  )
}
