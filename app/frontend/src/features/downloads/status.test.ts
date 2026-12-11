import { afterEach, expect, test } from 'vite-plus/test'

import { ConnectionStatus, DownloadStatus } from '@/gen/armadarr/v1/download_clients_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { connectionStatus, downloadStatus } from './status'

afterEach(() => {
  void setLocale('en', { reload: false })
})

test('labels a download status in the current locale', () => {
  expect(downloadStatus(DownloadStatus.PAUSED)).toEqual({ label: 'Paused', tone: 'idle' })
  void setLocale('fr', { reload: false })
  expect(downloadStatus(DownloadStatus.PAUSED)).toEqual({ label: 'En pause', tone: 'idle' })
})

test('labels a connection status in the current locale', () => {
  expect(connectionStatus(ConnectionStatus.UNREACHABLE).label).toBe('Unreachable')
  void setLocale('fr', { reload: false })
  expect(connectionStatus(ConnectionStatus.UNREACHABLE).label).toBe('Injoignable')
})
