import { create } from '@bufbuild/protobuf'
import { expect, test } from 'vite-plus/test'

import { SeriesSchema } from '@/gen/armadarr/v1/library_pb'

import { linkedEpisodes } from './link'

test('a linked release labels only its exact catalog episode IDs, including an unselected season', () => {
  const series = create(SeriesSchema, {
    seasons: [
      {
        episodes: [
          { id: 17, number: 2 },
          { id: 31, number: 3 },
        ],
        number: 1,
        selected: true,
      },
      {
        episodes: [
          { id: 7, number: 2 },
          { id: 59, number: 3 },
        ],
        number: 3,
        selected: false,
      },
    ],
  })
  expect(linkedEpisodes(series, [59, 17])).toEqual(['S01E02', 'S03E03'])
})
