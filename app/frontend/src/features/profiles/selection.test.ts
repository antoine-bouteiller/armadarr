import { create, equals } from '@bufbuild/protobuf'
import type { MessageInitShape } from '@bufbuild/protobuf'
import { afterEach, expect, test } from 'vite-plus/test'

import {
  AddedFormatGroupSchema,
  GuideGroupSchema,
  GuideKindSchema,
  GuidePresetSchema,
  ProfileKindSelectionSchema,
  SelectedFormatGroupsSchema,
  SelectedQualityDefinitionSchema,
} from '@/gen/armadarr/v1/profiles_pb'
import type { ProfileKindSelection } from '@/gen/armadarr/v1/profiles_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { applicableGroups, isFormatSynced, isGroupOn, kinds, removeProfile, setAllFormats, setFormat, setGroupOn, withoutObsolete } from './selection'

const format = (trashId: string, flags: { default?: boolean; required?: boolean } = {}) => ({ default: false, required: false, trashId, ...flags })

const unwanted = create(GuideGroupSchema, {
  default: true,
  entry: { name: 'Unwanted', trashId: 'unwanted' },
  formats: [
    format('br-disk', { default: true, required: true }),
    format('extras', { default: true }),
    format('ten-bit', { default: true }),
    format('scene'),
  ],
  profileIds: ['sqp', 'hd'],
})
const optional = create(GuideGroupSchema, {
  entry: { name: 'Optional', trashId: 'optional' },
  formats: [format('hybrid', { default: true }), format('imax'), format('remaster')],
  profileIds: ['sqp'],
})
const extra = create(GuideGroupSchema, {
  default: true,
  entry: { name: 'Extra', trashId: 'extra' },
  formats: [format('remux', { default: true }), format('ghost')],
  profileIds: ['sqp'],
})
const presets = [create(GuidePresetSchema, { qualities: [{ max: 60, min: 12.5, name: 'WEBDL-1080p', preferred: 25 }], type: 'streaming' })]
// A group may still name a format whose entry left the guide's list of custom formats.
const known = ['br-disk', 'extras', 'ten-bit', 'scene', 'hybrid', 'imax', 'remaster', 'remux']
const guide = create(GuideKindSchema, {
  formats: known.map((trashId) => ({ name: trashId, trashId })),
  groups: [unwanted, optional, extra],
  presets,
})

const selected = (...ids: string[]) =>
  create(ProfileKindSelectionSchema, { customFormatGroups: create(SelectedFormatGroupsSchema), qualityProfiles: ids.map((trashId) => ({ trashId })) })

const withGroups = (selection: ProfileKindSelection, groups: { add?: MessageInitShape<typeof AddedFormatGroupSchema>[]; skip?: string[] }) =>
  create(ProfileKindSelectionSchema, {
    ...selection,
    customFormatGroups: create(SelectedFormatGroupsSchema, {
      add: (groups.add ?? []).map((entry) => create(AddedFormatGroupSchema, entry)),
      skip: groups.skip ?? [],
    }),
  })

const formatOf = (trashId: string) => {
  const found = unwanted.formats.find((candidate) => candidate.trashId === trashId)
  if (found === undefined) {
    throw new Error(`no format ${trashId}`)
  }
  return found
}

const synced = (selection: ProfileKindSelection, group: typeof unwanted) =>
  group.formats.filter((candidate) => isFormatSynced(group, candidate, selection)).map((candidate) => candidate.trashId)

test('lists the groups that include a selected profile', () => {
  expect(applicableGroups(guide, selected()).map((group) => group.entry?.trashId)).toEqual([])
  expect(applicableGroups(guide, selected('hd')).map((group) => group.entry?.trashId)).toEqual(['unwanted'])
  expect(applicableGroups(guide, selected('hd', 'sqp')).map((group) => group.entry?.trashId)).toEqual(['unwanted', 'optional', 'extra'])
})

test('a default group is on unless skipped, and any other group is on only when added', () => {
  const none = selected('sqp')
  expect(isGroupOn(unwanted, none)).toBe(true)
  expect(isGroupOn(optional, none)).toBe(false)
  expect(isGroupOn(unwanted, withGroups(none, { skip: ['unwanted'] }))).toBe(false)
  expect(isGroupOn(optional, withGroups(none, { add: [{ trashId: 'optional' }] }))).toBe(true)
})

test('checks the formats a group syncs: required always, default unless excluded, the rest only when selected', () => {
  const none = selected('sqp')
  expect(synced(none, unwanted)).toEqual(['br-disk', 'extras', 'ten-bit'])
  const edited = withGroups(none, { add: [{ exclude: ['ten-bit'], select: ['scene'], trashId: 'unwanted' }] })
  expect(synced(edited, unwanted)).toEqual(['br-disk', 'extras', 'scene'])
  expect(synced(withGroups(none, { skip: ['unwanted'] }), unwanted)).toEqual([])
  const all = withGroups(none, { add: [{ selectAll: true, trashId: 'optional' }] })
  expect(synced(all, optional)).toEqual(['hybrid', 'imax', 'remaster'])
})

test('toggling a group writes skip for a default group and add for any other, and leaves no entry behind when switched back', () => {
  const none = selected('sqp')
  const skipped = setGroupOn(none, unwanted, false)
  expect(skipped.customFormatGroups?.skip).toEqual(['unwanted'])
  expect(skipped.customFormatGroups?.add).toEqual([])
  expect(setGroupOn(skipped, unwanted, true).customFormatGroups?.skip).toEqual([])

  const added = setGroupOn(none, optional, true)
  expect(added.customFormatGroups?.add.map((entry) => entry.trashId)).toEqual(['optional'])
  expect(setGroupOn(added, optional, false).customFormatGroups?.add).toEqual([])
})

test('selecting and excluding formats writes select for a non-default format and exclude for a default one', () => {
  const none = selected('sqp')
  const extras = formatOf('extras')
  const scene = formatOf('scene')
  const edited = setFormat(setFormat(none, unwanted, scene, true), unwanted, extras, false)
  expect(edited.customFormatGroups?.add).toMatchObject([{ exclude: ['extras'], select: ['scene'], selectAll: false, trashId: 'unwanted' }])
  // Undoing both edits leaves the default group as the guide has it.
  expect(setFormat(setFormat(edited, unwanted, scene, false), unwanted, extras, true).customFormatGroups?.add).toEqual([])
})

test('a required format cannot be changed', () => {
  const required = formatOf('br-disk')
  expect(setFormat(selected('sqp'), unwanted, required, false).customFormatGroups?.add).toEqual([])
  expect(setAllFormats(setFormat(selected('sqp'), unwanted, formatOf('scene'), true), unwanted, true).customFormatGroups?.add).toMatchObject([
    { exclude: [], selectAll: true },
  ])
  expect(setFormat(setAllFormats(selected('sqp'), unwanted, true), unwanted, required, false).customFormatGroups?.add).toMatchObject([
    { exclude: [] },
  ])
})

test('select all replaces the selected formats, and excluding a format then writes exclude', () => {
  const scene = formatOf('scene')
  const picked = setFormat(selected('sqp'), unwanted, scene, true)
  const all = setAllFormats(picked, unwanted, true)
  expect(all.customFormatGroups?.add).toMatchObject([{ exclude: [], select: [], selectAll: true }])
  const without = setFormat(all, unwanted, scene, false)
  expect(without.customFormatGroups?.add).toMatchObject([{ exclude: ['scene'], select: [], selectAll: true }])
  expect(setAllFormats(without, unwanted, false).customFormatGroups?.add).toEqual([])
})

test('removing a profile drops the added groups no selected profile includes any more, and keeps every skip', () => {
  const both = withGroups(selected('sqp', 'hd'), { add: [{ trashId: 'optional' }], skip: ['extra'] })
  const [, kept] = both.qualityProfiles
  const removed = removeProfile(guide, both, 'sqp')
  expect(removed.qualityProfiles).toEqual([kept])
  // Optional only applied through sqp, so its add entry would be refused. The skip of Extra stays for when a profile that includes it returns.
  expect(removed.customFormatGroups?.add).toEqual([])
  expect(removed.customFormatGroups?.skip).toEqual(['extra'])

  const stillApplies = removeProfile(guide, withGroups(selected('sqp', 'hd'), { add: [{ select: ['scene'], trashId: 'unwanted' }] }), 'sqp')
  expect(stillApplies.customFormatGroups?.add.map((entry) => entry.trashId)).toEqual(['unwanted'])
})

test('removes only the choices the guide no longer has, and leaves the rest as chosen', () => {
  const chosen = withGroups(selected('sqp'), {
    add: [
      // Still valid, though with a format the guide dropped, a format that became required, and one that is still there.
      { exclude: ['gone', 'br-disk', 'extras'], select: ['scene', 'vanished'], trashId: 'unwanted' },
      // The group left the guide.
      { select: ['x'], trashId: 'dropped' },
    ],
    skip: ['extra', 'dropped-too'],
  })
  const withDefinition = create(ProfileKindSelectionSchema, {
    ...chosen,
    qualityDefinition: create(SelectedQualityDefinitionSchema, {
      preferredRatio: 0.5,
      qualities: [
        { min: 1, name: 'WEBDL-1080p' },
        { min: 2, name: 'Gone-720p' },
      ],
      type: 'streaming',
    }),
  })
  const cleaned = withoutObsolete(guide, withDefinition)
  expect(cleaned.customFormatGroups?.add).toMatchObject([{ exclude: ['extras'], select: ['scene'], trashId: 'unwanted' }])
  expect(cleaned.customFormatGroups?.skip).toEqual(['extra'])
  expect(cleaned.qualityDefinition).toMatchObject({ preferredRatio: 0.5, qualities: [{ min: 1, name: 'WEBDL-1080p' }], type: 'streaming' })
  expect(cleaned.qualityProfiles).toEqual(withDefinition.qualityProfiles)
})

test('removes a chosen format the guide no longer lists, even while its group still names it', () => {
  const stale = withGroups(selected('sqp'), { add: [{ exclude: ['ghost'], select: ['ghost', 'remux'], trashId: 'extra' }] })
  expect(withoutObsolete(guide, stale).customFormatGroups?.add).toMatchObject([{ exclude: [], select: ['remux'], trashId: 'extra' }])
})

test('removes an added group no selected profile includes, and a preset the guide dropped', () => {
  const stale = create(ProfileKindSelectionSchema, {
    ...withGroups(selected('hd'), { add: [{ trashId: 'optional' }] }),
    qualityDefinition: create(SelectedQualityDefinitionSchema, { type: 'dropped-preset' }),
  })
  const cleaned = withoutObsolete(guide, stale)
  expect(cleaned.customFormatGroups?.add).toEqual([])
  expect(cleaned.qualityDefinition).toBeUndefined()
})

test('a selection without obsolete choices is unchanged', () => {
  const fine = withGroups(selected('sqp'), { add: [{ select: ['scene'], trashId: 'unwanted' }], skip: ['extra'] })
  expect(equals(ProfileKindSelectionSchema, withoutObsolete(guide, fine), fine)).toBe(true)
})

afterEach(() => {
  void setLocale('en', { reload: false })
})

test('the media kind labels follow the locale', () => {
  const [movie] = kinds
  expect([movie.label, movie.many]).toEqual(['Movies', 'movies'])
  void setLocale('fr', { reload: false })
  expect([movie.label, movie.many]).toEqual(['Films', 'films'])
})
