import type { Component } from 'svelte'

import Alert from '@/components/ui/data-display/icons/alert.svelte'
import Captions from '@/components/ui/data-display/icons/captions.svelte'
import Download from '@/components/ui/data-display/icons/download.svelte'
import Film from '@/components/ui/data-display/icons/film.svelte'
import History from '@/components/ui/data-display/icons/history.svelte'
import Home from '@/components/ui/data-display/icons/home.svelte'
import type { IconProps } from '@/components/ui/data-display/icons/icon-types'
import Inbox from '@/components/ui/data-display/icons/inbox.svelte'
import Radar from '@/components/ui/data-display/icons/radar.svelte'
import Sliders from '@/components/ui/data-display/icons/sliders.svelte'
import Sparkles from '@/components/ui/data-display/icons/sparkles.svelte'
import Tv from '@/components/ui/data-display/icons/tv.svelte'

export interface NavItem {
  href: `/${string}`
  icon: Component<IconProps>
  label: string
}

/** The tab bar shows the first four of these that the surface can see, in this order. */
export const tabHrefs: readonly NavItem['href'][] = ['/', '/movies', '/series', '/downloads', '/discover', '/requests']

export const navGroups: readonly { items: readonly NavItem[]; label?: string }[] = [
  {
    items: [
      { href: '/', icon: Home, label: 'Today' },
      { href: '/discover', icon: Sparkles, label: 'Discover' },
      { href: '/requests', icon: Inbox, label: 'Requests' },
    ],
  },
  {
    items: [
      { href: '/movies', icon: Film, label: 'Movies' },
      { href: '/series', icon: Tv, label: 'Series' },
    ],
    label: 'Library',
  },
  {
    items: [
      { href: '/downloads', icon: Download, label: 'Downloads' },
      { href: '/subtitles', icon: Captions, label: 'Subtitles' },
      { href: '/indexers', icon: Radar, label: 'Indexers' },
      { href: '/activity', icon: History, label: 'Activity' },
      { href: '/issues', icon: Alert, label: 'Issues' },
      { href: '/settings', icon: Sliders, label: 'Settings' },
    ],
    label: 'Manage',
  },
]
