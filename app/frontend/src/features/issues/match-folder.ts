import type { Issue } from '@/gen/armadarr/v1/issues_pb'

// The tokens docs/library/scan.spec.md [KD-1] accepts: `tmdb-N`, `tvdb-N` or `imdb-ttN`, with their `id` aliases, in braces or brackets.
const idToken = String.raw`(?:tmdb|tvdb)(?:id)?-\d+|imdb(?:id)?-tt\d+`
const idTokens = new RegExp(String.raw`\{(?:${idToken})\}|\[(?:${idToken})\]`, 'gi')
const trailingYear = /\s*\((?<year>\d{4})\)$/

/** What the first title search for an unmatched folder asks: its name without id tokens, and a trailing `(YYYY)` as the year (0 for none). */
export const titleSearchOf = (folderName: string) => {
  const name = folderName.replaceAll(idTokens, ' ').replaceAll(/\s+/g, ' ').trim()
  const year = trailingYear.exec(name)?.groups?.['year']
  return { query: year === undefined ? name : name.replace(trailingYear, ''), year: year === undefined ? 0 : Number(year) }
}

/** The id of the root folder an unmatched folder is in, from its `<id>/titles` scope. */
export const rootIdOfScope = (scope: string) => {
  const id = /^(?<id>\d+)\/titles$/.exec(scope)?.groups?.['id']
  return id === undefined || Number(id) === 0 ? undefined : Number(id)
}

/** The folder's own name: the last segment of the path the scan reported. */
export const folderNameOf = (subject: string) => subject.slice(subject.lastIndexOf('/') + 1)

/** Whether Match folder applies: a folder the library scan could not match, directly in a root folder. */
export const isMatchable = (issue: Pick<Issue, 'reason' | 'scope' | 'source'>) =>
  issue.source === 'library.scan' && issue.reason === 'unmatched_folder' && rootIdOfScope(issue.scope) !== undefined
