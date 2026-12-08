import { create } from '@bufbuild/protobuf'
import { createClient, createRouterTransport } from '@connectrpc/connect'
import { fn } from 'storybook/test'

import { IndexerFailure, IndexerKind, IndexerSchema, IndexerService } from '@/gen/armadarr/v1/indexers_pb'
import type {
  CreateTorznabIndexerRequest,
  GetTorznabCategoriesRequest,
  Indexer,
  TestIndexerRequest,
  UpdateIndexerRequest,
} from '@/gen/armadarr/v1/indexers_pb'

// Synthetic fixtures; the router transport does not contact any indexer.
export const builtIns = [
  create(IndexerSchema, { id: 1, kind: IndexerKind.KNABEN, name: 'Knaben', priority: 10, rss: true }),
  create(IndexerSchema, { id: 2, kind: IndexerKind.EZTV, name: 'EZTV', priority: 20, rss: true }),
  create(IndexerSchema, { id: 3, kind: IndexerKind.NYAA, name: 'Nyaa.si', priority: 25, rss: true }),
  create(IndexerSchema, { id: 4, kind: IndexerKind.LIME_TORRENTS, name: 'LimeTorrents', priority: 30, rss: true }),
  create(IndexerSchema, { id: 5, kind: IndexerKind.YGG_REBORN, lastResort: true, name: 'YggReborn', priority: 50 }),
]

export const stubIndexers = (seed: readonly Indexer[] = builtIns) => {
  let indexers = [...seed]
  let nextId = Math.max(...seed.map(({ id }) => id), 0) + 1
  const listIndexers = fn(() => ({ indexers }))
  const getTorznabCategories = fn(async (_request: GetTorznabCategoriesRequest) => ({
    movies: [
      { id: 2000, label: 'Movies' },
      { id: 2040, label: 'Movies / HD' },
    ],
    series: [{ id: 5000, label: 'TV' }],
  }))
  const createTorznabIndexer = fn(({ apiKey, lastResort, name, rss, settings }: CreateTorznabIndexerRequest) => {
    const indexer = create(IndexerSchema, {
      hasApiKey: apiKey !== undefined,
      id: nextId++,
      kind: IndexerKind.TORZNAB,
      lastResort,
      name,
      priority: 15,
      rss,
      settings: settings ? { kind: { case: 'torznab', value: settings } } : undefined,
    })
    indexers = [...indexers, indexer]
    return { indexer }
  })
  const updateIndexer = fn((request: UpdateIndexerRequest) => {
    const previous = indexers.find(({ id }) => id === request.id)
    if (!previous) {
      throw new Error('Unknown test indexer')
    }
    const change = request.credentialChange.case
    const indexer = create(IndexerSchema, {
      ...previous,
      enabled: change === 'clearPasskey' ? false : (request.enabled ?? previous.enabled),
      hasApiKey: change === 'apiKey' || (previous.hasApiKey && change !== 'clearApiKey'),
      hasPasskey: change === 'passkey' || (previous.hasPasskey && change !== 'clearPasskey'),
      lastResort: request.lastResort ?? previous.lastResort,
      name: request.name ?? previous.name,
      rss: request.rss ?? previous.rss,
      settings: request.settings ?? previous.settings,
    })
    indexers = indexers.map((row) => (row.id === indexer.id ? indexer : row))
    return { indexer }
  })
  const deleteTorznabIndexer = fn(({ id }: { id: number }) => {
    indexers = indexers.filter((row) => row.id !== id)
    return {}
  })
  const testIndexer = fn((_request: TestIndexerRequest) => ({ elapsed: { nanos: 410_000_000 }, failure: IndexerFailure.BLOCKED }))
  const client = createClient(
    IndexerService,
    createRouterTransport((router) => {
      router.service(IndexerService, {
        createTorznabIndexer,
        deleteTorznabIndexer,
        getIndexerStats: () => ({ stats: [] }),
        getTorznabCategories,
        listIndexers,
        testIndexer,
        updateIndexer,
      })
    })
  )
  return {
    client,
    createTorznabIndexer,
    deleteTorznabIndexer,
    getTorznabCategories,
    listIndexers,
    reset: () => {
      indexers = [...seed]
      nextId = Math.max(...seed.map(({ id }) => id), 0) + 1
      for (const mock of [createTorznabIndexer, deleteTorznabIndexer, getTorznabCategories, listIndexers, testIndexer, updateIndexer]) {
        mock.mockReset()
      }
    },
    testIndexer,
    updateIndexer,
  }
}
