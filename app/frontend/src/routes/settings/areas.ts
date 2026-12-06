interface SettingsArea {
  href: `/settings/${string}`
  label: string
}

/** One entry per settings area, in menu order. `/settings` opens the first. */
export const settingsAreas: readonly [SettingsArea, ...SettingsArea[]] = [
  { href: '/settings/download-clients', label: 'Download clients' },
  { href: '/settings/profiles', label: 'Profiles' },
  { href: '/settings/library', label: 'Library' },
  { href: '/settings/tasks', label: 'Tasks' },
]
