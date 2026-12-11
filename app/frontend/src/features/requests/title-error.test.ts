import { Code, ConnectError } from '@connectrpc/connect'
import { afterEach, expect, test } from 'vite-plus/test'

import { setLocale } from '@/lib/paraglide/runtime'

import { titleError } from './title-error'

afterEach(() => {
  void setLocale('en', { reload: false })
})

test('known title and request errors use the current locale', () => {
  void setLocale('fr', { reload: false })
  const errors = [Code.AlreadyExists, Code.NotFound, Code.FailedPrecondition, Code.Unavailable, Code.InvalidArgument]
  expect(errors.map((code) => titleError(new ConnectError('Server detail', code)))).toEqual([
    'Ce titre ou cette saison est déjà demandé ou suivi.',
    'Le titre ou la saison est introuvable.',
    'Le titre ou les options de demande ont changé.',
    'Le service est temporairement indisponible.',
    'Le titre ou les options de demande ne sont pas valides.',
  ])
})

test('an unmapped error keeps the server message', () => {
  expect(titleError(new ConnectError('Server detail', Code.Internal))).toBe('Server detail')
})
