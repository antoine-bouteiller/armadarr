import { error } from '@sveltejs/kit'

import { navGroups } from '@/components/navigation/nav-items'

import type { PageLoad } from './$types'

// A screen's own route takes precedence over this one, so a section leaves the placeholder once it ships.
export const load: PageLoad = ({ params }) => {
  const item = navGroups.flatMap((group) => group.items).find((candidate) => candidate.href === `/${params.section}`)
  if (item === undefined) {
    error(404, 'Not found')
  }
  return { item }
}
