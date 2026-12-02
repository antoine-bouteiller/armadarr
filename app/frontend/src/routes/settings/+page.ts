import { redirect } from '@sveltejs/kit'

import { isVisibleOn } from '@/components/navigation/surface-routes'
import type { Surface } from '@/gen/armadarr/v1/session_pb'

import { settingsAreas } from './areas'

// The public surface shows no settings area, so there `/settings` stays put and the shell answers not found.
export const load = async ({ parent }: { parent: () => Promise<{ surface: Surface }> }) => {
  const { surface } = await parent()
  const [first] = settingsAreas
  if (isVisibleOn(surface, first.href)) {
    redirect(307, first.href)
  }
}
