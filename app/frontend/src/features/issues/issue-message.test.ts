import { expect, test } from 'vite-plus/test'

import { issueMessage } from './issue-message'

const root = { source: 'library.scan', subject: '/mnt/usb/movies' }

const rootCases: { reason: string; params: Record<string, string>; expected: string }[] = [
  {
    expected: 'Impossible de lire le dossier racine /mnt/usb/movies : permission denied.',
    params: { error: 'permission denied' },
    reason: 'root_folder_unreadable',
  },
  {
    expected: 'Le dossier racine /mnt/usb/movies est anormalement vide.',
    params: {},
    reason: 'root_folder_empty',
  },
]

test.each(rootCases)('translates $reason in French with its fixed params', ({ reason, params, expected }) => {
  expect(issueMessage({ ...root, params, reason }, 'fr')).toBe(expected)
})

test('substitutes the localized language name for missing Plex audio', () => {
  const issue = { params: { language: 'de' }, reason: 'plex_audio_missing', source: 'plex.sync', subject: 'plex' }
  expect(issueMessage(issue, 'fr')).toBe('Plex ne trouve aucune piste audio en allemand.')
})

test('uses a localized generic sentence for an unknown issue', () => {
  expect(issueMessage({ ...root, params: {}, reason: 'future_reason' }, 'fr')).toBe('Les détails de ce problème sont indisponibles.')
})

test.each(['library.refresh', 'library.scan'])('uses the provider display name sent by %s', (source) => {
  expect(issueMessage({ ...root, params: { error: 'connection refused', provider: 'TMDB' }, reason: 'metadata_unavailable', source }, 'fr')).toBe(
    'Les métadonnées de TMDB sont indisponibles : connection refused'
  )
})
