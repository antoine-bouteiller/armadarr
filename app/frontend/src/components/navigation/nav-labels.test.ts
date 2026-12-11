import { afterEach, describe, expect, it } from 'vite-plus/test'

import { Surface } from '@/gen/armadarr/v1/session_pb'
import { setLocale } from '@/lib/paraglide/runtime'
import { settingsAreas } from '@/routes/settings/areas'

import { navGroups } from './nav-items'
import { startLink } from './surface-routes'

const labels = () => navGroups.map((group) => [group.label, group.items.map((item) => item.label)])

describe('navigation labels', () => {
  afterEach(() => {
    void setLocale('en', { reload: false })
  })

  it('follows the current locale', () => {
    expect(labels()[1]).toEqual(['Library', ['Movies', 'Series']])
    expect(startLink(Surface.PRIVATE).label).toBe('Go to Today')
    expect(settingsAreas[0].label).toBe('Download clients')

    void setLocale('fr', { reload: false })

    expect(labels()[1]).toEqual(['Bibliothèque', ['Films', 'Séries']])
    expect(startLink(Surface.PRIVATE).label).toBe('Aller à Aujourd’hui')
    expect(settingsAreas[0].label).toBe('Clients de téléchargement')
  })
})
