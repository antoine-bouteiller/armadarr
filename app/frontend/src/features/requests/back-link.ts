import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { m } from '@/lib/paraglide/messages'

export interface TitleOpener {
  url: string
  entryId?: string
}

export interface BackTarget {
  href: string
  entryId?: string
  label: string
  search: boolean
}

const browser = globalThis.navigation
let pushedFrom: string | undefined = undefined
browser?.addEventListener('currententrychange', ({ from, navigationType }) => {
  pushedFrom = navigationType === 'push' ? from.id : undefined
})

export const previousEntry = () => {
  const current = browser?.currentEntry
  return current ? browser.entries()[current.index - 1] : undefined
}

export const titleOpener = (from: URL): TitleOpener => {
  const previous = previousEntry()
  return { entryId: previous?.url === from.href && previous.id === pushedFrom ? previous.id : undefined, url: from.href }
}

interface Origin {
  opener?: TitleOpener
  kind: LibraryMediaKind
  /** The page shows the library block, so its title belongs to a grid. */
  libraryBlock: boolean
}

const grid = (kind: LibraryMediaKind) =>
  kind === LibraryMediaKind.MOVIE ? { href: '/movies', label: m.library_movies() } : { href: '/series', label: m.library_series() }

const opened = ({ pathname, search, searchParams, hash }: URL): BackTarget | undefined => {
  const href = `${pathname}${search}${hash}`
  if (pathname === '/movies' || pathname === '/series') {
    return { ...grid(pathname === '/movies' ? LibraryMediaKind.MOVIE : LibraryMediaKind.SERIES), href, search: false }
  }
  if (pathname === '/discover') {
    return { href, label: m.nav_discover(), search: false }
  }
  if (pathname === '/discover/search') {
    const credits = searchParams.has('person')
    return { href, label: credits ? m.title_back_to_credits() : m.title_back_to_results(), search: true }
  }
  return undefined
}

/** Where the back link of a title page leads: its opener, else its grid with the library block, else Discover. */
export const resolveBack = ({ opener, kind, libraryBlock }: Origin): BackTarget => {
  const target = opener === undefined ? undefined : opened(new URL(opener.url))
  if (target !== undefined) {
    return { ...target, entryId: opener?.entryId }
  }
  return libraryBlock ? { ...grid(kind), search: false } : { href: '/discover', label: m.nav_discover(), search: false }
}
