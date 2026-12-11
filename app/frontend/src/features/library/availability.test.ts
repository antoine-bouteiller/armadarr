import { afterEach, expect, test } from 'vite-plus/test'

import { LibraryAvailability, SeriesStatus } from '@/gen/armadarr/v1/library_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { availability, minimumAvailabilityOptions, seriesStatusLabel } from './availability'

afterEach(() => {
  void setLocale('en', { reload: false })
})

test('labels availability, status and options in English', () => {
  expect(availability(LibraryAvailability.MISSING).label).toBe('Missing')
  expect(seriesStatusLabel(SeriesStatus.ENDED)).toBe('Ended')
  expect(seriesStatusLabel(SeriesStatus.UNSPECIFIED)).toBe('')
  expect(minimumAvailabilityOptions().map(({ label }) => label)).toEqual(['Announced', 'In cinemas', 'Released'])
})

test('labels availability, status and options in the current locale at call time', () => {
  void setLocale('fr', { reload: false })
  expect(availability(LibraryAvailability.MISSING).label).toBe('À récupérer')
  expect(seriesStatusLabel(SeriesStatus.ENDED)).toBe('Terminée')
  expect(minimumAvailabilityOptions().map(({ label }) => label)).toEqual(['Annoncé', 'Au cinéma', 'Sorti'])
})
