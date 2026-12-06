import { expect, test } from 'vite-plus/test'

import { folderNameOf, rootIdOfScope, titleSearchOf } from './match-folder'

test.each([
  ['Life of Pi (2012) {tmdb-999999}', 'Life of Pi', 2012],
  ['Life of Pi (2012)', 'Life of Pi', 2012],
  ['Life of Pi', 'Life of Pi', 0],
  ['Show [tvdbid-318408]', 'Show', 0],
  ['Show (2016) [tmdbid-67070] {imdb-tt0123456}', 'Show', 2016],
  ['Show {imdbid-tt7} {tmdb-1}', 'Show', 0],
  ['Blade Runner 2049 (2017)', 'Blade Runner 2049', 2017],
  ['Wall-E (2008) {tmdb-10681}', 'Wall-E', 2008],
  ['(500) Days of Summer (2009) {tmdb-19913}', '(500) Days of Summer', 2009],
  ['Gone {tmdb-abc}', 'Gone {tmdb-abc}', 0],
  ['Gone {tmdb-1]', 'Gone {tmdb-1]', 0],
])('the search for %j is %j in %i', (folder, query, year) => {
  expect(titleSearchOf(folder)).toEqual({ query, year })
})

test.each([
  ['2/titles', 2],
  ['17/titles', 17],
  ['2', undefined],
  ['2/titles/extra', undefined],
  ['titles', undefined],
  ['0/titles', undefined],
  ['run', undefined],
])('the root of scope %j is %j', (scope, id) => {
  expect(rootIdOfScope(scope)).toBe(id)
})

test('a folder is named by the last segment of its path', () => {
  expect(folderNameOf('/mnt/media/movies/Life of Pi (2012) {tmdb-999999}')).toBe('Life of Pi (2012) {tmdb-999999}')
})
