import { Surface } from '@/gen/armadarr/v1/session_pb'
import { m } from '@/lib/paraglide/messages'

import { navGroups, tabHrefs } from './nav-items'

const requests = '/requests'
/** The full-screen search page, which the public surface serves with Discover. */
export const searchPath = '/discover/search'
const publicPaths = new Set(['/discover', searchPath, requests])
const titlePage = /^\/(?:movie|tv)\/[1-9]\d*$/

// Service access is enforced by the listener, not by the route allowlist.
export const isVisibleOn = (surface: Surface, path: string) => surface === Surface.PRIVATE || publicPaths.has(path) || titlePage.test(path)

export const startLink = (surface: Surface) =>
  surface === Surface.PRIVATE ? { href: '/', label: m.nav_go_to_today() } : { href: requests, label: m.nav_go_to_requests() }

export const visibleNavGroups = (surface: Surface) =>
  navGroups
    .map((group) => ({ ...group, items: group.items.filter((item) => isVisibleOn(surface, item.href)) }))
    .filter((group) => group.items.length > 0)

/** Splits the visible nav items between the tab bar and its More dialog. */
export const tabBarItems = (surface: Surface) => {
  const items = visibleNavGroups(surface).flatMap((group) => group.items)
  const tabs = tabHrefs.flatMap((href) => items.filter((item) => item.href === href)).slice(0, 4)
  return { more: items.filter((item) => !tabs.includes(item)), tabs }
}
