<script module lang="ts">
  import { create } from '@bufbuild/protobuf'
  import { ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import { CheckResponseSchema, HealthService, Status } from '@/gen/armadarr/v1/health_pb'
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
  <AppShell currentPath="/downloads" health={reachable}>
    <h1>Downloads</h1>
  </AppShell>
</Story>

<Story
  name="Server unreachable"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    await waitFor(() => expect(within(canvasElement).getByRole('status')).toHaveTextContent('Server unreachable'))
  }}
>
  <AppShell currentPath="/" health={unreachable}>
    <h1>Today</h1>
  </AppShell>
</Story>

<Story
  name="Theme and search"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(canvas.getByRole('button', { name: 'Dark' }))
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
  <AppShell currentPath="/" health={reachable}>
    <h1>Today</h1>
  </AppShell>
</Story>
