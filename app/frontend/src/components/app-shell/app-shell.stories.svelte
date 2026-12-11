<script module lang="ts">
  import { desktop, phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { setTheme } from '@/lib/client/theme.svelte'

  import AppShell from './app-shell.svelte'

  const { Story } = defineMeta({ parameters: { layout: 'fullscreen' }, title: 'App Shell/App Shell' })
</script>

<Story name="Overview" asChild>
  <AppShell currentPath="/downloads" surface={Surface.PRIVATE}>
    <h1>Downloads</h1>
  </AppShell>
</Story>

<Story name="Public surface" asChild>
  <AppShell currentPath="/requests" surface={Surface.PUBLIC}>
    <h1>Requests</h1>
  </AppShell>
</Story>

<Story
  name="Desktop"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const sidebar = within(await canvas.findByRole('complementary'))
    await expect(window.innerWidth).toBe(widthOf('desktop'))
    await expect(sidebar.getByRole('link', { name: 'Downloads' })).toHaveAttribute('aria-current', 'page')
    await expect(sidebar.getByRole('link', { name: 'Today' })).not.toHaveAttribute('aria-current')
    await expect(canvas.queryByRole('button', { name: 'More' })).toBeNull()
    await userEvent.keyboard('{Meta>}k{/Meta}')
    await expect(canvas.getByRole('combobox', { name: 'Search' })).toHaveFocus()

    try {
      await userEvent.click(sidebar.getByRole('button', { name: 'Dark' }))
      await expect(document.documentElement).toHaveAttribute('data-theme', 'dark')
      await expect(localStorage.getItem('armadarr-theme')).toBe('dark')
      await userEvent.click(sidebar.getByRole('button', { name: 'Follow the system' }))
      await expect(document.documentElement).not.toHaveAttribute('data-theme')
      await expect(localStorage.getItem('armadarr-theme')).toBeNull()
    } finally {
      setTheme('system')
    }
  }}
>
  <AppShell currentPath="/downloads" surface={Surface.PRIVATE}>
    <h1>Downloads</h1>
  </AppShell>
</Story>

<Story
  name="Phone"
  asChild
  tags={['!dev']}
  globals={phone}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const tabBar = await canvas.findByRole('navigation', { name: 'Main' })
    const nav = within(tabBar)
    const more = nav.getByRole('button', { name: 'More' })
    await expect(window.innerWidth).toBe(widthOf('phone'))
    await expect(tabBar.getBoundingClientRect().bottom).toBe(window.innerHeight)
    await expect(canvas.getByRole('complementary', { hidden: true })).not.toBeVisible()
    await expect(nav.getAllByRole('link').map((link) => link.textContent?.trim())).toEqual(['Today', 'Movies', 'Series', 'Downloads'])
    await expect(nav.getByRole('link', { name: 'Downloads' })).toHaveAttribute('aria-current', 'page')
    await expect(more).not.toHaveAttribute('aria-current')
    await expect(canvas.getByRole('link', { name: 'Armadarr' })).toHaveAttribute('href', '/')
    // The narrow top bar's field is a link to the search page, which has no shortcut to show.
    await expect(canvas.getByRole('link', { name: 'Search movies, series and people' })).toHaveAttribute('href', '/discover/search')
    await expect(canvas.queryByText('⌘K')).toBeNull()

    await userEvent.click(more)
    const dialog = within(await canvas.findByRole('dialog', { name: 'More' }))
    await expect(dialog.getAllByRole('link').map((link) => link.textContent?.trim())).toEqual([
      'Discover',
      'Requests',
      'Subtitles',
      'Indexers',
      'Activity',
      'Issues',
      'Settings',
    ])
    try {
      await userEvent.click(within(dialog.getByRole('group', { name: 'Theme' })).getByRole('button', { name: 'Dark' }))
      await expect(document.documentElement).toHaveAttribute('data-theme', 'dark')
      const settings = dialog.getByRole('link', { name: 'Settings' })
      settings.addEventListener('click', (event) => event.preventDefault(), { once: true })
      await userEvent.click(settings)
      await waitFor(() => expect(canvas.queryByRole('dialog', { name: 'More' })).toBeNull())
    } finally {
      setTheme('system')
    }
  }}
>
  <AppShell currentPath="/downloads" surface={Surface.PRIVATE}>
    <h1>Downloads</h1>
  </AppShell>
</Story>
