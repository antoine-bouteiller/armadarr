import { searchPath } from '@/components/navigation/surface-routes'
import { parseTitleId } from '@/features/library/title-id'

export interface SearchEntry {
  depth: number
  direct?: true
  fromResults?: true
}

export const searchHref = (query: string, person?: number) => {
  const params = new URLSearchParams()
  if (query !== '') {
    params.set('q', query)
  }
  if (person !== undefined) {
    params.set('person', String(person))
  }
  const search = params.toString()
  return search === '' ? searchPath : `${searchPath}?${search}`
}

export const readSearch = ({ searchParams }: { searchParams: Pick<URLSearchParams, 'get'> }) => ({
  person: parseTitleId(searchParams.get('person') ?? ''),
  query: searchParams.get('q') ?? '',
})

export const openedEntry: SearchEntry = { depth: 1 }

const directEntry: SearchEntry = { depth: 0, direct: true }

export const resultsEntry = ({ depth, direct }: SearchEntry = directEntry): SearchEntry => ({ depth, ...(direct && { direct }) })

export const personEntry = (from: SearchEntry | undefined): SearchEntry => {
  const results = resultsEntry(from)
  return { ...results, depth: results.depth + 1, fromResults: true }
}

export const leaveSearch = (entry: SearchEntry = directEntry) => ({ back: entry.depth, replaceWithDiscover: entry.direct === true })
