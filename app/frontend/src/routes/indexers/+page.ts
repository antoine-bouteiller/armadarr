import { redirect } from '@sveltejs/kit'

export const load = ({ url }: { url: URL }) => redirect(307, `/settings/indexers${url.search}`)
