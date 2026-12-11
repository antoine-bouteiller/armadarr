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
import { m } from '@/lib/paraglide/messages'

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
      {
        href: '/',
        icon: Home,
        get label() {
          return m.nav_today()
        },
      },
      {
        href: '/discover',
        icon: Sparkles,
        get label() {
          return m.nav_discover()
        },
      },
      {
        href: '/requests',
        icon: Inbox,
        get label() {
          return m.nav_requests()
        },
      },
    ],
  },
  {
    items: [
      {
        href: '/movies',
        icon: Film,
        get label() {
          return m.nav_movies()
        },
      },
      {
        href: '/series',
        icon: Tv,
        get label() {
          return m.nav_series()
        },
      },
    ],
    get label() {
      return m.nav_library()
    },
  },
  {
    items: [
      {
        href: '/downloads',
        icon: Download,
        get label() {
          return m.nav_downloads()
        },
      },
      {
        href: '/subtitles',
        icon: Captions,
        get label() {
          return m.nav_subtitles()
        },
      },
      {
        href: '/indexers',
        icon: Radar,
        get label() {
          return m.nav_indexers()
        },
      },
      {
        href: '/activity',
        icon: History,
        get label() {
          return m.nav_activity()
        },
      },
      {
        href: '/issues',
        icon: Alert,
        get label() {
          return m.nav_issues()
        },
      },
      {
        href: '/settings',
        icon: Sliders,
        get label() {
          return m.nav_settings()
        },
      },
    ],
    get label() {
      return m.nav_manage()
    },
  },
]
