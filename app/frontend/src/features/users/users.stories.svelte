<script module lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import { stubRequestList } from '@storybook-helpers/request-list-stub'
  import type { StoredUser } from '@storybook-helpers/request-list-stub'
  import { desktop, phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import { toasts } from '@/components/ui/feedback/toast/toasts.svelte'
  import { setLocale } from '@/lib/paraglide/runtime'

  import Users from './users.svelte'

  const { Story } = defineMeta({ component: Users, parameters: { layout: 'padded' }, title: 'Features/Users' })

  const people: readonly StoredUser[] = [
    { autoApprove: false, email: 'hugo@example.com', id: 1, joinedAt: Date.parse('2024-03-15T12:00:00'), requestCount: 2 },
    { autoApprove: false, email: 'carl@example.com', id: 2, joinedAt: Date.parse('2024-05-01T12:00:00'), requestCount: 1 },
    { autoApprove: true, email: 'nina@example.com', id: 3, joinedAt: Date.parse('2024-05-16T12:00:00'), requestCount: 1 },
  ]

  const listing = stubRequestList({ requestDefaults: true, users: people })
  const toggling = stubRequestList({ users: people })
  const defaulting = stubRequestList({ users: people })
  const empty = stubRequestList({ users: [] })
  const failedDefault = stubRequestList({ requestDefaults: true, users: people })
  const failedUpdate = stubRequestList({ users: people })
  let writeGate = Promise.resolve()
  const heldDefault = stubRequestList({ beforeUpdateDefaults: () => writeGate, users: people })
  const french = stubRequestList({ users: people })

  type Stub = ReturnType<typeof stubRequestList>

  const reset = (stub: Stub) => () => {
    stub.reset()
    toasts.splice(0)
  }

  const received = (handler: { mock: { calls: readonly (readonly unknown[])[] } }) => handler.mock.calls.map(([request]) => request)

  const rowOf = (canvas: ReturnType<typeof within>, email: string) => {
    const row = canvas.getByText(email).closest('li')
    if (row === null) {
      throw new Error(`no row for ${email}`)
    }
    return within(row)
  }
</script>

{#snippet screen(stub: Stub)}
  <Users client={stub.admin} />
  <Toaster />
{/snippet}

<Story name="Users" asChild globals={desktop} beforeEach={reset(listing)}>
  {@render screen(listing)}
</Story>

<Story name="Users on a phone" asChild globals={phone} beforeEach={reset(listing)}>
  {@render screen(listing)}
</Story>

<Story
  name="New-user checkbox and each user's Auto-approve"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(listing)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const newUsers = within(await canvas.findByRole('region', { name: 'New users' }))
    await waitFor(() => expect(newUsers.getByRole('checkbox', { name: /Approve their requests automatically/ })).toBeChecked())
    await expect(newUsers.getByText(/Anyone your Cloudflare Access policy admits/)).toBeVisible()
    await expect(listing.getRequestDefaults).toHaveBeenCalledTimes(1)

    // The list holds each user's email, when they joined, how many requests they made, and their own switch.
    const users = within(canvas.getByRole('region', { name: 'Users' }))
    await expect(await users.findAllByRole('listitem')).toHaveLength(3)
    await expect(users.getAllByRole('listitem').map((item) => within(item).getByText(/@example\.com$/).textContent)).toEqual([
      'carl@example.com',
      'hugo@example.com',
      'nina@example.com',
    ])
    await expect(rowOf(users, 'hugo@example.com').getByText(/^Joined .+ · 2 requests$/)).toBeVisible()
    await expect(rowOf(users, 'carl@example.com').getByText(/^Joined .+ · 1 request$/)).toBeVisible()
    await expect(users.getByRole('checkbox', { name: 'Auto-approve for carl@example.com' })).not.toBeChecked()
    await expect(users.getByRole('checkbox', { name: 'Auto-approve for nina@example.com' })).toBeChecked()
    await expect(listing.listUsers).toHaveBeenCalledTimes(1)
  }}
>
  {@render screen(listing)}
</Story>

<Story
  name="Toggling a user"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(toggling)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const users = within(await canvas.findByRole('region', { name: 'Users' }))
    await userEvent.click(await users.findByRole('checkbox', { name: 'Auto-approve for carl@example.com' }))

    await waitFor(() => expect(toggling.updateUser).toHaveBeenCalledTimes(1))
    await expect(received(toggling.updateUser)).toMatchObject([{ autoApprove: true, id: 2 }])
    await expect(await canvas.findAllByText('carl@example.com’s requests are approved automatically.')).not.toHaveLength(0)
    await waitFor(() => expect(users.getByRole('checkbox', { name: 'Auto-approve for carl@example.com' })).toBeChecked())
    await expect(toggling.updateRequestDefaults).not.toHaveBeenCalled()

    const nina = users.getByRole('checkbox', { name: 'Auto-approve for nina@example.com' })
    await waitFor(() => expect(nina).toBeEnabled())
    await userEvent.click(nina)
    await waitFor(() => expect(toggling.updateUser).toHaveBeenCalledTimes(2))
    await expect(received(toggling.updateUser).at(-1)).toMatchObject({ autoApprove: false, id: 3 })
    await expect(await canvas.findAllByText('nina@example.com’s requests wait for you.')).not.toHaveLength(0)
  }}
>
  {@render screen(toggling)}
</Story>

<Story
  name="Changing the new-user default"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(defaulting)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const checkbox = await canvas.findByRole('checkbox', { name: /Approve their requests automatically/ })
    await userEvent.click(checkbox)

    await waitFor(() => expect(defaulting.updateRequestDefaults).toHaveBeenCalledTimes(1))
    await expect(received(defaulting.updateRequestDefaults)).toMatchObject([{ defaults: { autoApprove: true } }])
    await expect(await canvas.findAllByText('New users’ requests are approved automatically.')).not.toHaveLength(0)
    await expect(checkbox).toBeChecked()
    // A user's own setting stays as it was: the default applies to people who sign in later.
    const users = within(canvas.getByRole('region', { name: 'Users' }))
    await expect(rowOf(users, 'carl@example.com').getByRole('checkbox')).not.toBeChecked()
    await expect(rowOf(users, 'nina@example.com').getByRole('checkbox')).toBeChecked()

    await userEvent.click(checkbox)
    await waitFor(() => expect(defaulting.updateRequestDefaults).toHaveBeenCalledTimes(2))
    await expect(received(defaulting.updateRequestDefaults).at(-1)).toMatchObject({ defaults: { autoApprove: false } })
  }}
>
  {@render screen(defaulting)}
</Story>

<Story
  name="Without a user"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(empty)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'No users yet' })).toBeVisible()
    await expect(canvas.getByText('A person appears here after their first sign-in.')).toBeVisible()
  }}
>
  {@render screen(empty)}
</Story>

<Story
  name="Users in French"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    reset(french)()
    void setLocale('fr', { reload: false })
    return () => {
      void setLocale('en', { reload: false })
    }
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const users = within(await canvas.findByRole('region', { name: 'Utilisateurs' }))
    await expect(await users.findAllByRole('checkbox', { name: /^Approbation automatique pour .+@example\.com$/ })).toHaveLength(3)
    await expect(users.getByText('Inscrit le 15 mars 2024 · 2 demandes')).toBeVisible()
    await expect(users.getAllByText(/^Inscrit le .+ · 1 demande$/)).toHaveLength(2)
  }}
>
  {@render screen(french)}
</Story>

<Story
  name="New-user default cannot be reordered while a save is held"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(heldDefault)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const checkbox = await canvas.findByRole('checkbox', { name: /Approve their requests automatically/ })
    const first = Promise.withResolvers<void>()
    writeGate = first.promise
    try {
      await userEvent.click(checkbox)
      await waitFor(() => expect(heldDefault.updateRequestDefaults).toHaveBeenCalledTimes(1))
      writeGate = Promise.resolve()
      await userEvent.click(checkbox)
    } finally {
      first.resolve()
      writeGate = Promise.resolve()
    }
    await canvas.findByText('New users’ requests are approved automatically.')
    await expect(heldDefault.updateRequestDefaults).toHaveBeenCalledTimes(1)
    await expect(checkbox).toBeChecked()
    await expect((await heldDefault.admin.getRequestDefaults({})).defaults?.autoApprove).toBe(true)
  }}
>
  {@render screen(heldDefault)}
</Story>

<Story
  name="Rejected user switch rolls back even when recovery fails"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(failedUpdate)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const users = within(await canvas.findByRole('region', { name: 'Users' }))
    const nina = await waitFor(() => rowOf(users, 'nina@example.com'))
    failedUpdate.updateUser.mockRejectedValueOnce(new ConnectError('permission state changed', Code.FailedPrecondition))
    failedUpdate.listUsers.mockRejectedValueOnce(new ConnectError('offline', Code.Unavailable))
    const checkbox = nina.getByRole('checkbox')
    await userEvent.click(checkbox)
    await waitFor(() => expect(failedUpdate.listUsers).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(checkbox).toBeChecked())
    await expect(await users.findByText('The users could not be listed.')).toBeVisible()
    await expect(users.getByText('Something went wrong. offline')).toBeVisible()
    await expect(nina.getByRole('alert')).toHaveTextContent('Something went wrong. permission state changed')
    await expect(checkbox).toBeDisabled()
    await userEvent.click(users.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(users.queryByText('The users could not be listed.')).toBeNull())
    await expect(checkbox).toBeChecked()
  }}
>
  {@render screen(failedUpdate)}
</Story>

<Story
  name="An unconfirmed default holds the saved value and offers a recovery read"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(failedDefault)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const checkbox = await canvas.findByRole('checkbox', { name: /Approve their requests automatically/ })
    failedDefault.updateRequestDefaults.mockRejectedValueOnce(new ConnectError('write timed out', Code.DeadlineExceeded))
    failedDefault.getRequestDefaults.mockRejectedValueOnce(new ConnectError('offline', Code.Unavailable))
    await userEvent.click(checkbox)
    await expect(await canvas.findByText('Something went wrong. write timed out')).toBeVisible()
    const retry = await canvas.findByRole('button', { name: 'Try again' })
    await expect(checkbox).toBeChecked()
    await expect(checkbox).toBeDisabled()
    await userEvent.click(retry)
    await waitFor(() => expect(checkbox).toBeEnabled())
    await expect(checkbox).toBeChecked()
  }}
>
  {@render screen(failedDefault)}
</Story>
