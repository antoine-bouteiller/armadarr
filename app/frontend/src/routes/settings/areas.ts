import { m } from '@/lib/paraglide/messages'

interface SettingsArea {
  href: `/settings/${string}`
  label: string
}

/** One entry per settings area, in menu order. `/settings` opens the first. */
export const settingsAreas: readonly [SettingsArea, ...SettingsArea[]] = [
  {
    href: '/settings/download-clients',
    get label() {
      return m.nav_settings_download_clients()
    },
  },
  {
    href: '/settings/indexers',
    get label() {
      return m.nav_indexers()
    },
  },
  {
    href: '/settings/profiles',
    get label() {
      return m.nav_settings_profiles()
    },
  },
  {
    href: '/settings/library',
    get label() {
      return m.nav_settings_library()
    },
  },
  {
    href: '/settings/subtitles',
    get label() {
      return m.nav_subtitles()
    },
  },
  {
    href: '/settings/plex',
    get label() {
      return m.nav_settings_plex()
    },
  },
  {
    href: '/settings/tasks',
    get label() {
      return m.nav_settings_tasks()
    },
  },
  {
    href: '/settings/users',
    get label() {
      return m.users_title()
    },
  },
]
