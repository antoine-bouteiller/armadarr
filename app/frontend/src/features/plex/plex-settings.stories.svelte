<script module lang="ts">
  import { timestampFromDate } from '@bufbuild/protobuf/wkt'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, spyOn, userEvent, waitFor, within } from 'storybook/test'

  import { PlexService } from '@/gen/armadarr/v1/plex_pb'
  import type { CheckPlexLinkRequest, SelectPlexTargetRequest } from '@/gen/armadarr/v1/plex_pb'

  import PlexSettings from './plex-settings.svelte'

  const { Story } = defineMeta({ component: PlexSettings, parameters: { layout: 'padded' }, title: 'Settings/Plex' })

  const authUrl = 'https://app.plex.tv/auth#?clientID=client&code=code&context[device][product]=Armadarr'
  const pinId = 42n
  const nas = { machineIdentifier: 'nas', name: 'Living room' }
  const other = { machineIdentifier: 'other', name: 'Remote server' }
  const owner = { owner: true, protected: false, title: 'Alex', uuid: 'owner' }
  const managed = { owner: false, protected: true, title: 'Jules', uuid: 'managed' }
  const stubPlex = (selection?: { serverName: string; userTitle: string }) => {
    const getPlex = fn(async () => ({ link: selection && { accountLinked: true, ...selection } }))
    const startPlexLink = fn(async () => ({ authUrl, expiresAt: timestampFromDate(new Date(Date.now() + 60_000)), pinId }))
    const checkPlexLink = fn(async (_request: CheckPlexLinkRequest) => ({ link: { accountLinked: true, ...selection }, linked: true }))
    const listPlexTargets = fn(async () => ({
      selectedServer: selection ? nas.machineIdentifier : '',
      selectedUser: selection ? owner.uuid : '',
      servers: [nas, other],
      users: [owner, managed],
    }))
    const selectPlexTarget = fn(async ({ machineIdentifier, userUuid }: SelectPlexTargetRequest) => ({
      link: {
        accountLinked: true,
        serverName: machineIdentifier === nas.machineIdentifier ? nas.name : other.name,
        userTitle: userUuid === owner.uuid ? owner.title : managed.title,
      },
    }))
    const unlinkPlex = fn(async () => ({}))
    const client = createClient(
      PlexService,
      createRouterTransport(({ service }) =>
        service(PlexService, { checkPlexLink, getPlex, listPlexTargets, selectPlexTarget, startPlexLink, unlinkPlex })
      )
    )
    return { checkPlexLink, client, getPlex, listPlexTargets, selectPlexTarget, startPlexLink, unlinkPlex }
  }

  const stubTab = () => {
    const replace = fn()
    const close = fn()
    // A same-origin blank tab is the only Window surface the settings page needs.
    const tab = { close, location: { replace }, opener: globalThis } as unknown as Window
    const open = spyOn(globalThis, 'open').mockReturnValue(tab)
    return { close, open, replace, tab }
  }

  const unlinked = stubPlex()
  const linked = stubPlex({ serverName: nas.name, userTitle: owner.title })
  const signingIn = stubPlex()
  const choosing = stubPlex({ serverName: nas.name, userTitle: owner.title })
  const unlinking = stubPlex({ serverName: nas.name, userTitle: owner.title })
  const expired = stubPlex()
  const refused = stubPlex({ serverName: nas.name, userTitle: owner.title })
  const rejectedPin = stubPlex({ serverName: nas.name, userTitle: owner.title })
  const blockedSelection = stubPlex({ serverName: nas.name, userTitle: owner.title })
</script>

<Story name="Not linked" asChild>
  <PlexSettings client={unlinked.client} />
</Story>

<Story name="Linked" asChild>
  <PlexSettings client={linked.client} />
</Story>

<Story
  name="Signing in waits for Plex approval"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const { open, replace, tab } = stubTab()
    try {
      const checks: number[] = []
      signingIn.checkPlexLink
        .mockImplementationOnce(async () => {
          checks.push(performance.now())
          return { link: { accountLinked: false }, linked: false }
        })
        .mockImplementationOnce(async () => {
          checks.push(performance.now())
          throw new ConnectError('Plex unavailable', Code.Unavailable)
        })
        .mockImplementationOnce(async () => {
          checks.push(performance.now())
          return { link: { accountLinked: true }, linked: true }
        })
      signingIn.startPlexLink.mockImplementationOnce(async () => {
        await expect(open).toHaveBeenCalledTimes(1)
        return { authUrl, expiresAt: timestampFromDate(new Date(Date.now() + 60_000)), pinId }
      })

      const connect = await canvas.findByRole('button', { name: 'Connect' })
      const clickedAt = performance.now()
      await userEvent.click(connect)
      await waitFor(() => expect(replace).toHaveBeenCalledWith(authUrl))
      await expect(tab.opener).toBeNull()
      await expect(connect).toBeDisabled()
      await expect(canvas.getByText('Waiting for you to sign in on Plex…')).toBeVisible()
      await expect(signingIn.checkPlexLink).not.toHaveBeenCalled()
      await waitFor(() => expect(signingIn.checkPlexLink).toHaveBeenCalledTimes(1), { timeout: 3500 })
      await expect(canvas.getByText('Waiting for you to sign in on Plex…')).toBeVisible()
      await waitFor(() => expect(signingIn.checkPlexLink).toHaveBeenCalledTimes(2), { timeout: 3500 })
      await expect(canvas.getByText('Waiting for you to sign in on Plex…')).toBeVisible()
      await expect(await canvas.findByText('Plex account linked', {}, { timeout: 3500 })).toBeVisible()
      await expect(signingIn.startPlexLink).toHaveBeenCalledTimes(1)
      await expect(signingIn.checkPlexLink).toHaveBeenCalledTimes(3)
      for (const [index, checkedAt] of checks.entries()) {
        await expect(signingIn.checkPlexLink).toHaveBeenNthCalledWith(index + 1, expect.objectContaining({ pinId }), expect.anything())
        await expect(checkedAt - (checks[index - 1] ?? clickedAt)).toBeGreaterThanOrEqual(1900)
      }
      const server = await canvas.findByRole('combobox', { name: 'Server' })
      const save = canvas.getByRole('button', { name: 'Save' })
      await expect(save).toBeDisabled()
      await userEvent.selectOptions(server, nas.machineIdentifier)
      await expect(save).toBeDisabled()
      await userEvent.selectOptions(canvas.getByRole('combobox', { name: 'Plex Home user' }), owner.uuid)
      await expect(save).toBeEnabled()
      await expect(signingIn.selectPlexTarget).not.toHaveBeenCalled()
    } finally {
      open.mockRestore()
    }
  }}
>
  <PlexSettings client={signingIn.client} />
</Story>

<Story
  name="Saving a server and Plex Home user"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const server = await canvas.findByRole('combobox', { name: 'Server' })
    const user = canvas.getByRole('combobox', { name: 'Plex Home user' })
    const save = canvas.getByRole('button', { name: 'Save' })
    await expect(server).toHaveDisplayValue(nas.name)
    await expect(user).toHaveDisplayValue(owner.title)
    await expect(save).toBeEnabled()
    await expect(canvas.queryByLabelText('Plex Home PIN')).toBeNull()

    await userEvent.selectOptions(server, other.machineIdentifier)
    await userEvent.selectOptions(user, managed.uuid)
    const pin = await canvas.findByLabelText('Plex Home PIN')
    await expect(pin).toHaveAttribute('type', 'password')
    await userEvent.type(pin, '0123')
    await userEvent.click(save)
    await expect(choosing.selectPlexTarget).toHaveBeenLastCalledWith(
      expect.objectContaining({ machineIdentifier: other.machineIdentifier, pin: '0123', userUuid: managed.uuid }),
      expect.anything()
    )
    await expect(await canvas.findByText('Linked to Remote server as Jules.')).toBeVisible()
    await expect(pin).toHaveValue('')

    await userEvent.selectOptions(user, owner.uuid)
    await expect(canvas.queryByLabelText('Plex Home PIN')).toBeNull()
    await userEvent.click(save)
    await expect(await canvas.findByText('Linked to Remote server as Alex.')).toBeVisible()
    await expect(choosing.selectPlexTarget).toHaveBeenLastCalledWith(
      expect.objectContaining({ machineIdentifier: other.machineIdentifier, pin: '', userUuid: owner.uuid }),
      expect.anything()
    )
  }}
>
  <PlexSettings client={choosing.client} />
</Story>

<Story
  name="Unlinking requires confirmation and preserves the selection on failure"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const unlink = await canvas.findByRole('button', { name: 'Unlink' })
    const chooseUnlinkAction = async (name: 'Cancel' | 'Unlink') => {
      await userEvent.click(unlink)
      const dialog = await canvas.findByRole('dialog', { name: 'Unlink Plex?' })
      // The native close event can arrive after the dialog leaves the accessibility tree.
      const closed = new Promise<void>((resolve) => {
        dialog.addEventListener('close', () => resolve(), { once: true })
      })
      await userEvent.click(within(dialog).getByRole('button', { name }))
      await closed
    }

    await chooseUnlinkAction('Cancel')
    await expect(unlinking.unlinkPlex).not.toHaveBeenCalled()

    unlinking.unlinkPlex.mockRejectedValueOnce(new ConnectError('connection interrupted', Code.Unavailable))
    await chooseUnlinkAction('Unlink')
    await expect(await canvas.findByText('Could not unlink Plex.')).toBeVisible()
    await expect(canvas.getByText('Linked to Living room as Alex.')).toBeVisible()
    await expect(canvas.getByRole('combobox', { name: 'Server' })).toHaveDisplayValue(nas.name)

    await chooseUnlinkAction('Unlink')
    await expect(await canvas.findByRole('button', { name: 'Connect' })).toBeEnabled()
    await expect(canvas.getByText('Plex is not linked.')).toBeVisible()
    await expect(canvas.queryByRole('combobox', { name: 'Server' })).toBeNull()
    await expect(unlinking.unlinkPlex).toHaveBeenCalledTimes(2)
  }}
>
  <PlexSettings client={unlinking.client} />
</Story>

<Story
  name="An expired sign-in can be retried"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const { open, replace, close } = stubTab()
    try {
      expired.startPlexLink.mockRejectedValueOnce(new ConnectError('upstream unavailable', Code.Unavailable))
      expired.checkPlexLink.mockRejectedValueOnce(new ConnectError('expired', Code.FailedPrecondition))
      const connect = await canvas.findByRole('button', { name: 'Connect' })
      await userEvent.click(connect)
      await expect(await canvas.findByText('Could not sign in to Plex. Try again.')).toBeVisible()
      await expect(close).toHaveBeenCalledTimes(1)
      await expect(replace).not.toHaveBeenCalled()

      await userEvent.click(connect)
      await expect(await canvas.findByText('The Plex sign-in expired. Start again.', {}, { timeout: 3500 })).toBeVisible()
      await expect(connect).toBeEnabled()
      await expect(expired.checkPlexLink).toHaveBeenCalledTimes(1)
      await expect(expired.listPlexTargets).not.toHaveBeenCalled()
    } finally {
      open.mockRestore()
    }
  }}
>
  <PlexSettings client={expired.client} />
</Story>

<Story
  name="Signing in again preserves the saved target"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const { open } = stubTab()
    try {
      const savedStatus = 'Linked to Living room as Alex.'
      await expect(await canvas.findByText(savedStatus)).toBeVisible()
      await expect(await canvas.findByText('Plex refused the account sign-in. Sign in again to load servers and users.')).toBeVisible()
      await userEvent.click(canvas.getByRole('button', { name: 'Sign in again' }))
      await expect(canvas.getByText(savedStatus)).toBeVisible()
      await expect(await canvas.findByRole('combobox', { name: 'Server' }, { timeout: 3500 })).toHaveDisplayValue(nas.name)
      await expect(canvas.getByText(savedStatus)).toBeVisible()
      await expect(refused.selectPlexTarget).not.toHaveBeenCalled()
    } finally {
      open.mockRestore()
    }
  }}
  beforeEach={() => {
    refused.listPlexTargets.mockRejectedValueOnce(new ConnectError('token refused', Code.FailedPrecondition))
  }}
>
  <PlexSettings client={refused.client} />
</Story>

<Story
  name="A rejected PIN is cleared and not echoed"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    rejectedPin.selectPlexTarget.mockRejectedValueOnce(new ConnectError('invalid PIN 9001', Code.InvalidArgument))
    await userEvent.selectOptions(await canvas.findByRole('combobox', { name: 'Plex Home user' }), managed.uuid)
    const pin = canvas.getByLabelText('Plex Home PIN')
    await userEvent.type(pin, '9001')
    const save = canvas.getByRole('button', { name: 'Save' })
    await userEvent.click(save)
    await expect(await canvas.findByRole('alert')).toHaveTextContent('Check the selected Plex server, user and PIN, then try again.')
    await expect(canvas.queryByText(/9001/)).toBeNull()
    await expect(pin).toHaveValue('')
    await expect(canvas.getByText('Linked to Living room as Alex.')).toBeVisible()

    await userEvent.click(save)
    await expect(await canvas.findByText('Linked to Living room as Jules.')).toBeVisible()
    await expect(rejectedPin.selectPlexTarget).toHaveBeenLastCalledWith(
      expect.objectContaining({ pin: '', userUuid: managed.uuid }),
      expect.anything()
    )
  }}
>
  <PlexSettings client={rejectedPin.client} />
</Story>

<Story
  name="A blocked target selection offers both recovery options"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.selectOptions(await canvas.findByRole('combobox', { name: 'Plex Home user' }), managed.uuid)
    const save = canvas.getByRole('button', { name: 'Save' })
    for (const reason of ['missing user grant', 'account token refused']) {
      blockedSelection.selectPlexTarget.mockRejectedValueOnce(new ConnectError(reason, Code.FailedPrecondition))
      await userEvent.click(save)
      const alert = await canvas.findByRole('alert')
      await expect(alert).toHaveTextContent(
        "Could not save the Plex server and user. Check the user's access to the server or sign in to Plex again."
      )
      await expect(alert).not.toHaveTextContent(reason)
    }
    await expect(blockedSelection.selectPlexTarget).toHaveBeenCalledTimes(2)
    await expect(canvas.getByText('Linked to Living room as Alex.')).toBeVisible()
  }}
>
  <PlexSettings client={blockedSelection.client} />
</Story>
