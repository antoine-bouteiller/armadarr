import { Code, ConnectError } from '@connectrpc/connect'
import { afterEach, expect, test } from 'vite-plus/test'

import { ErrorDetailSchema } from '@/gen/armadarr/v1/errors_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { connectMessage } from './error-message'

afterEach(() => {
  void setLocale('en', { reload: false })
})

test('words a known reason with its parameters in French', () => {
  void setLocale('fr', { reload: false })
  const error = new ConnectError('indexer name is already in use', Code.AlreadyExists, undefined, [
    { desc: ErrorDetailSchema, value: { params: { name: 'Knaben' }, reason: 'indexer_name_taken' } },
  ])

  expect(connectMessage(error)).toBe('Le nom « Knaben » est déjà utilisé par un indexeur.')
})

test('keeps the server message after a French fallback for an unknown reason', () => {
  void setLocale('fr', { reload: false })
  const error = new ConnectError('server explanation', Code.FailedPrecondition, undefined, [
    { desc: ErrorDetailSchema, value: { reason: 'future_reason' } },
  ])

  expect(connectMessage(error)).toBe('Une erreur est survenue. server explanation')
})

test('keeps the message from a non-Connect error', () => {
  expect(connectMessage(new Error('connection lost'))).toContain('connection lost')
})

test.each([
  { expected: 'Impossible de récupérer les métadonnées.', params: {}, reason: 'request_metadata_unavailable' },
  {
    expected: 'Impossible de récupérer les métadonnées : connection refused',
    params: { error: 'connection refused' },
    reason: 'library_metadata_unavailable',
  },
])('words $reason with params $params', ({ reason, expected, params }) => {
  void setLocale('fr', { reload: false })
  const error = new ConnectError('metadata provider unavailable', Code.Unavailable, undefined, [
    { desc: ErrorDetailSchema, value: { params, reason } },
  ])

  expect(connectMessage(error)).toBe(expected)
})

test('words an episode conflict with camelCase IDs', () => {
  const error = new ConnectError('episode number conflict', Code.FailedPrecondition, undefined, [
    {
      desc: ErrorDetailSchema,
      value: { params: { episode: '4', incomingId: '205', retainedId: '104', season: '1' }, reason: 'episode_number_conflict' },
    },
  ])

  expect(connectMessage(error)).toBe('TVDB episode 205 now uses season 1, episode 4, but episode 104 still has a file.')
})
