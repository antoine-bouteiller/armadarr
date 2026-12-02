import { expect, test } from 'vite-plus/test'

import { Surface } from '@/gen/armadarr/v1/session_pb'

import { load } from './+page'

const openAs = (surface: Surface) => load({ parent: () => Promise.resolve({ surface }) })

test('the root opens Requests on the public surface, where the installed app starts', async () => {
  await expect(openAs(Surface.PUBLIC)).rejects.toMatchObject({ location: '/requests', status: 307 })
})

test('the root stays on Today on the private surface', async () => {
  await expect(openAs(Surface.PRIVATE)).resolves.toBeUndefined()
})
