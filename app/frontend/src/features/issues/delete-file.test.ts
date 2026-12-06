import { expect, test } from 'vite-plus/test'

import { isDeletableFile } from './delete-file'

test.each([
  ['library.scan', 'unexpected_file', '/mnt/media/movies/Film (2020)/poster.jpg', true],
  ['library.scan', 'unexpected_file', '/mnt/media/movies/notes.txt', true],
  ['library.scan', 'ambiguous', '/mnt/media/series/Show/Season 01/Show - S01E01-B.MKV', true],
  ['library.scan', 'ambiguous', '/mnt/media/movies/Two Files (2001) {tmdb-11}', false],
  ['library.scan', 'unmatched_file', '/mnt/media/series/Show/Show - S09E01.mkv', false],
  ['library.remove_season', 'unexpected_file', '/mnt/media/series/Show/Show - S01E01.mkv', false],
])('a %s %s issue on %j offers Delete file: %s', (source, reason, subject, deletable) => {
  expect(isDeletableFile({ reason, source, subject })).toBe(deletable)
})
