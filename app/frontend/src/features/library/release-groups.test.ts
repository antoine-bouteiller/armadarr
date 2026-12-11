import { create } from '@bufbuild/protobuf'
import { afterEach, expect, test } from 'vite-plus/test'

import { GrabOfferSchema } from '@/gen/armadarr/v1/grabbing_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { groupReleases } from './release-groups'

afterEach(() => {
  void setLocale('en', { reload: false })
})

const release = (title: string, score: bigint | undefined, { matchesTarget = true, qualityAllowed = true, reasons = [] as string[] } = {}) =>
  create(GrabOfferSchema, { matchesTarget, qualityAllowed, reasons, releaseTitle: title, score })

const offers = [
  release('Eligible 20', 20n),
  release('Wrong year', 100n, { matchesTarget: false }),
  release('Wrong audio', 60n, { reasons: ['not_original_audio'] }),
  release('Unscored', undefined, { reasons: ['score_unknown'] }),
  release('Zero', 0n, { reasons: ['score_below_minimum'] }),
  release('Disallowed quality', 80n, { qualityAllowed: false, reasons: ['quality_not_allowed'] }),
  release('Wrong and disallowed', 120n, { matchesTarget: false, qualityAllowed: false }),
  release('Eligible 40', 40n),
]

const titles = (groups: ReturnType<typeof groupReleases>['groups']) => groups.map(({ rows }) => rows.map((row) => row.releaseTitle))

test('ranks within each match group, filters only invalid quality, and keeps zero above unknown', () => {
  const filtered = groupReleases(offers, true)
  expect(filtered.hidden).toBe(2)
  expect(titles(filtered.groups)).toEqual([['Eligible 40', 'Eligible 20'], ['Wrong audio', 'Zero', 'Unscored'], ['Wrong year']])

  const unfiltered = groupReleases(offers, false)
  expect(unfiltered.hidden).toBe(0)
  expect(titles(unfiltered.groups)).toEqual([
    ['Eligible 40', 'Eligible 20'],
    ['Disallowed quality', 'Wrong audio', 'Zero', 'Unscored'],
    ['Wrong and disallowed', 'Wrong year'],
  ])
})

test('labels the groups in the current locale', () => {
  expect(groupReleases(offers, true).groups.map(({ label }) => label)).toEqual(['Ready to grab', 'Matched but rejected', 'Wrong or unmatched'])
  void setLocale('fr', { reload: false })
  expect(groupReleases(offers, true).groups.map(({ label }) => label)).toEqual([
    'Prêtes à récupérer',
    'Associées mais rejetées',
    'Incorrectes ou non associées',
  ])
})
