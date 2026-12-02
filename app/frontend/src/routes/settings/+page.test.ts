import { expect, test } from 'vite-plus/test'

import { Surface } from '@/gen/armadarr/v1/session_pb'

import { load } from './+page'

const openAs = (surface: Surface) => load({ parent: () => Promise.resolve({ surface }) })

test('the settings index opens its first area on the private surface', async () => {
  await expect(openAs(Surface.PRIVATE)).rejects.toMatchObject({ location: '/settings/download-clients', status: 307 })
})

test('the settings index stays put on the public surface, where the shell answers not found', async () => {
  await expect(openAs(Surface.PUBLIC)).resolves.toBeUndefined()
})
