import { error } from '@sveltejs/kit'

import { parseTitleId } from '@/features/library/title-id'

import type { PageLoad } from './$types'

export const load: PageLoad = ({ params }) => {
  const id = parseTitleId(params.id)
  if (id === undefined) {
    error(404, 'Not found')
  }
  return { id }
}
