<script module lang="ts">
  import { create } from '@bufbuild/protobuf'
  import { ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import { CheckResponseSchema, HealthService, Status } from '@/gen/armadarr/v1/health_pb'
  import { GetSessionResponseSchema, SessionService, Surface } from '@/gen/armadarr/v1/session_pb'
  import { setTheme } from '@/lib/client/theme.svelte'

  import AppShell from './app-shell.svelte'

  const { Story } = defineMeta({ parameters: { layout: 'fullscreen' }, title: 'App Shell/App Shell' })

  const healthAnswering = (check: () => ReturnType<typeof create<typeof CheckResponseSchema>>) =>
    createClient(
      HealthService,
      createRouterTransport(({ service }) => {
        service(HealthService, { check })
      })
    )

  const sessionFor = (surface: Surface) =>
    createClient(
      SessionService,
      createRouterTransport(({ service }) => {
        service(SessionService, { getSession: () => create(GetSessionResponseSchema, { surface }) })
      })
    )

  const privateSession = sessionFor(Surface.PRIVATE)
  const publicSession = sessionFor(Surface.PUBLIC)

  const reachable = healthAnswering(() => create(CheckResponseSchema, { status: Status.OK }))
  const unreachable = healthAnswering(() => {
    throw new ConnectError('down')
  })
</script>

<Story
  name="Overview"
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await waitFor(() => expect(canvas.getByRole('status')).toHaveTextContent('Server connected'))
    await expect(canvas.getByRole('link', { name: 'Downloads' })).toHaveAttribute('aria-current', 'page')
    await expect(canvas.getByRole('link', { name: 'Today' })).not.toHaveAttribute('aria-current')
  }}
>
  {#await privateSession.getSession({}) then session}
    <AppShell currentPath="/downloads" health={reachable} surface={session.surface}>
      <h1>Downloads</h1>
    </AppShell>
  {/await}
</Story>

<Story
  name="Server unreachable"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    await waitFor(() => expect(within(canvasElement).getByRole('status')).toHaveTextContent('Server unreachable'))
  }}
>
  {#await privateSession.getSession({}) then session}
    <AppShell currentPath="/" health={unreachable} surface={session.surface}>
      <h1>Today</h1>
    </AppShell>
  {/await}
</Story>

<Story
  name="Theme and search"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Dark' }))
    await expect(document.documentElement).toHaveAttribute('data-theme', 'dark')
    await expect(localStorage.getItem('armadarr-theme')).toBe('dark')
    await userEvent.click(canvas.getByRole('button', { name: 'Follow the system' }))
    await expect(document.documentElement).not.toHaveAttribute('data-theme')
    await expect(localStorage.getItem('armadarr-theme')).toBeNull()
    setTheme('system')
    await userEvent.keyboard('{Meta>}k{/Meta}')
    await expect(canvas.getByRole('textbox', { name: 'Search' })).toHaveFocus()
  }}
>
  {#await privateSession.getSession({}) then session}
    <AppShell currentPath="/" health={reachable} surface={session.surface}>
      <h1>Today</h1>
    </AppShell>
  {/await}
</Story>

<Story
  name="Private surface"
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const nav = within(await canvas.findByRole('navigation', { name: 'Main' }))
    for (const name of ['Today', 'Requests', 'Downloads', 'Indexers', 'Settings']) {
      await expect(nav.getByRole('link', { name })).toBeVisible()
    }
    await expect(canvas.getByRole('heading', { name: 'Settings content' })).toBeVisible()
    await expect(canvas.queryByRole('heading', { name: 'Page not found' })).toBeNull()
    await expect(canvas.getByRole('link', { name: 'Armadarr' })).toHaveAttribute('href', '/')
  }}
>
  {#await privateSession.getSession({}) then session}
    <AppShell currentPath="/settings" health={reachable} surface={session.surface}>
      <h1>Settings content</h1>
    </AppShell>
  {/await}
</Story>

<Story
  name="Public surface"
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const nav = within(await canvas.findByRole('navigation', { name: 'Main' }))
    await expect(nav.getAllByRole('link').map((link) => link.textContent?.trim())).toEqual(['Requests'])
    await expect(canvas.getByRole('link', { name: 'Armadarr' })).toHaveAttribute('href', '/requests')
    await expect(canvas.getByRole('heading', { name: 'Requests content' })).toBeVisible()
  }}
>
  {#await publicSession.getSession({}) then session}
    <AppShell currentPath="/requests" health={reachable} surface={session.surface}>
      <h1>Requests content</h1>
    </AppShell>
  {/await}
</Story>

<Story
  name="Public surface hides other routes"
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Page not found' })).toBeVisible()
    await expect(canvas.queryByRole('heading', { name: 'Settings content' })).toBeNull()
    await expect(canvas.getByRole('link', { name: 'Go to Requests' })).toHaveAttribute('href', '/requests')
  }}
>
  {#await publicSession.getSession({}) then session}
    <AppShell currentPath="/settings" health={reachable} surface={session.surface}>
      <h1>Settings content</h1>
    </AppShell>
  {/await}
</Story>

<Story
  name="Public surface hides Today"
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Page not found' })).toBeVisible()
    await expect(canvas.queryByRole('heading', { name: 'Today content' })).toBeNull()
  }}
>
  {#await publicSession.getSession({}) then session}
    <AppShell currentPath="/" health={reachable} surface={session.surface}>
      <h1>Today content</h1>
    </AppShell>
  {/await}
</Story>

<Story
  name="Public surface hides request descendants"
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Page not found' })).toBeVisible()
    await expect(canvas.queryByRole('heading', { name: 'Request content' })).toBeNull()
  }}
>
  {#await publicSession.getSession({}) then session}
    <AppShell currentPath="/requests/42" health={reachable} surface={session.surface}>
      <h1>Request content</h1>
    </AppShell>
  {/await}
</Story>
