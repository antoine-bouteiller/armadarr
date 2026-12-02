import { redirect } from '@sveltejs/kit'

import { isVisibleOn, startLink } from '@/components/navigation/surface-routes'
import type { Surface } from '@/gen/armadarr/v1/session_pb'

// The web app manifest's start_url is `/` on both surfaces.
export const load = async ({ parent }: { parent: () => Promise<{ surface: Surface }> }) => {
  const { surface } = await parent()
  if (!isVisibleOn(surface, '/')) {
    redirect(307, startLink(surface).href)
  }
}
