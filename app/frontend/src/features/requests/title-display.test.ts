import { create } from '@bufbuild/protobuf'
import { afterEach, expect, test } from 'vite-plus/test'

import { LibraryAvailability, LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { TitleCrewMemberSchema, TitleDetailsSchema } from '@/gen/armadarr/v1/requests_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { crewEntries, isoDate, posterBadge, statusLabel, titleFacts, titleStatus } from './title-display'

afterEach(() => {
  void setLocale('en', { reload: false })
})

test('a day from TMDB is written in the current locale and kept in its own day', () => {
  expect(isoDate('2024-02-28')).toBe('Feb 28, 2024')
  void setLocale('fr', { reload: false })
  expect(isoDate('2024-02-28')).toBe('28 févr. 2024')
})

test('a date that is not a day is shown as it came', () => {
  expect(isoDate('')).toBe('')
  expect(isoDate('2024')).toBe('2024')
})

test('TMDB statuses and jobs are worded in the locale, and an unknown one stays as TMDB wrote it', () => {
  expect(statusLabel('Returning Series')).toBe('Returning series')
  expect(statusLabel('Post Production')).toBe('Post-production')
  expect(statusLabel('Something New')).toBe('Something New')
  const crew = [create(TitleCrewMemberSchema, { jobs: ['Director', 'Gaffer'], name: 'Ana Ruiz' })]
  expect(crewEntries(crew)).toEqual([{ jobs: 'Director, Gaffer', name: 'Ana Ruiz' }])

  void setLocale('fr', { reload: false })

  expect(statusLabel('Returning Series')).toBe('Série en cours')
  expect(statusLabel('Upcoming')).toBe('À venir')
  expect(crewEntries(crew)).toEqual([{ jobs: 'Réalisation, Gaffer', name: 'Ana Ruiz' }])
})

test('a crew member lists every job once, worded in the locale', () => {
  const crew = [create(TitleCrewMemberSchema, { jobs: ['Director', 'Screenplay', 'Director'], name: 'Denis Villeneuve' })]
  expect(crewEntries(crew)).toEqual([{ jobs: 'Director, Screenplay', name: 'Denis Villeneuve' }])

  void setLocale('fr', { reload: false })

  expect(crewEntries(crew)).toEqual([{ jobs: 'Réalisation, Scénario', name: 'Denis Villeneuve' }])
})

test('a movie shows its year and runtime, and a series its year, status and runtime', () => {
  const details = create(TitleDetailsSchema, { status: 'Returning Series' })
  expect(titleFacts({ details: undefined, genres: [], kind: LibraryMediaKind.MOVIE, runtimeMinutes: 167, year: 2024 })).toEqual(['2024', '167 min'])
  expect(titleFacts({ details, genres: [], kind: LibraryMediaKind.SERIES, runtimeMinutes: 50, year: 2022 })).toEqual(['2022', 'Continuing', '50 min'])
  expect(titleFacts({ details: undefined, genres: [], kind: LibraryMediaKind.MOVIE, runtimeMinutes: 0, year: 0 })).toEqual([])
})

test('the status is the availability of a library title, or Requested while a request waits', () => {
  expect(titleStatus({ availability: LibraryAvailability.PARTIAL, inLibrary: true, requested: true })).toEqual({ label: 'Partial', tone: 'wait' })
  expect(titleStatus({ availability: LibraryAvailability.UNSPECIFIED, inLibrary: false, requested: true })).toEqual({
    label: 'Requested',
    tone: 'info',
  })
  expect(titleStatus({ availability: LibraryAvailability.UNSPECIFIED, inLibrary: false, requested: false })).toBeUndefined()
})

test('a poster badge shows availability, Requested or nothing', () => {
  expect(posterBadge({ availability: LibraryAvailability.AVAILABLE, inLibrary: true, requested: false })).toEqual({
    icon: 'check',
    label: 'Available',
    tone: 'ok',
  })
  expect(posterBadge({ availability: LibraryAvailability.MISSING, inLibrary: true, requested: false })).toMatchObject({ icon: 'alert', tone: 'fail' })
  expect(posterBadge({ availability: LibraryAvailability.UNSPECIFIED, inLibrary: false, requested: true })).toEqual({
    icon: 'clock',
    label: 'Requested',
    tone: 'info',
  })
  expect(posterBadge({ availability: LibraryAvailability.UNSPECIFIED, inLibrary: false, requested: false })).toBeUndefined()
})
