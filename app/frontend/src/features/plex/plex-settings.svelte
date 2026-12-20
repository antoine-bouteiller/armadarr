<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'
  import { onMount } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type { ListPlexTargetsResponse, PlexLink, PlexService } from '@/gen/armadarr/v1/plex_pb'
  import { m } from '@/lib/paraglide/messages'

  const { client }: { client: Client<typeof PlexService> } = $props()

  const interval = 2000
  const lifecycle = new AbortController()
  const { signal } = lifecycle
  let timer: ReturnType<typeof setTimeout> | undefined = undefined
  let link = $state.raw<PlexLink>()
  let action = $state<'load' | 'list' | 'signIn' | 'save' | 'unlink' | undefined>('load')
  let loadFailed = $state(false)
  let failure = $state<string>()
  let targets = $state.raw<ListPlexTargetsResponse>()
  let targetsFailure = $state<Code>()
  let confirmUnlink = $state(false)
  let machineIdentifier = $state('')
  let userUuid = $state('')

  const id = $props.id()
  const accountLinked = $derived(link?.accountLinked === true)
  const status = $derived.by(() => {
    if (link?.serverName && link.userTitle) {
      return m.plex_linked_to({ server: link.serverName, user: link.userTitle })
    }
    return accountLinked ? m.plex_account_linked() : m.plex_not_linked()
  })
  const selectedUser = $derived(targets?.users.find((user) => user.uuid === userUuid))
  const busy = $derived(action !== undefined)

  const loadTargets = async () => {
    action = 'list'
    targets = undefined
    targetsFailure = undefined
    try {
      const response = await client.listPlexTargets({}, { signal })
      targets = response
      machineIdentifier = response.servers.some((server) => server.machineIdentifier === response.selectedServer) ? response.selectedServer : ''
      userUuid = response.users.some((user) => user.uuid === response.selectedUser) ? response.selectedUser : ''
    } catch (error) {
      if (!signal.aborted) {
        targetsFailure = ConnectError.from(error).code
      }
    } finally {
      action = undefined
    }
  }

  const load = async () => {
    action = 'load'
    loadFailed = false
    try {
      const { link: current } = await client.getPlex({}, { signal })
      link = current
      if (current?.accountLinked) {
        await loadTargets()
      }
    } catch {
      if (!signal.aborted) {
        loadFailed = true
      }
    } finally {
      action = undefined
    }
  }

  onMount(() => {
    void load()
    return () => {
      clearTimeout(timer)
      lifecycle.abort()
    }
  })

  const signInFailed = (message: string) => {
    failure = message
    action = undefined
  }

  const poll = (pinId: bigint, expiresAt: number) => {
    timer = setTimeout(
      async () => {
        const remaining = expiresAt - Date.now()
        if (remaining <= 0) {
          signInFailed(m.plex_link_expired())
          return
        }
        try {
          const { link: current, linked } = await client.checkPlexLink({ pinId }, { signal, timeoutMs: remaining })
          if (signal.aborted) {
            return
          }
          if (linked) {
            link = current
            void loadTargets()
          } else {
            poll(pinId, expiresAt)
          }
        } catch (error) {
          if (!signal.aborted) {
            const { code } = ConnectError.from(error)
            if (code === Code.Unavailable) {
              poll(pinId, expiresAt)
            } else if (code === Code.FailedPrecondition || code === Code.DeadlineExceeded) {
              signInFailed(m.plex_link_expired())
            } else {
              signInFailed(code === Code.NotFound ? m.plex_link_replaced() : m.plex_link_failed())
            }
          }
        }
      },
      Math.min(interval, Math.max(0, expiresAt - Date.now()))
    )
  }

  const connect = async () => {
    // Open on the click, before waiting on the RPC, so popup blockers allow the tab.
    const tab = globalThis.open('', '_blank')
    if (tab === null) {
      signInFailed(m.plex_popup_blocked())
      return
    }
    tab.opener = null
    failure = undefined
    action = 'signIn'
    try {
      const { authUrl, expiresAt, pinId } = await client.startPlexLink({}, { signal })
      if (signal.aborted) {
        tab.close()
        return
      }
      if (expiresAt === undefined) {
        throw new Error('Missing sign-in expiry')
      }
      tab.location.replace(authUrl)
      poll(pinId, timestampDate(expiresAt).getTime())
    } catch {
      tab.close()
      if (!signal.aborted) {
        signInFailed(m.plex_link_failed())
      }
    }
  }

  const save = async (event: SubmitEvent & { currentTarget: HTMLFormElement }) => {
    event.preventDefault()
    if (busy || !machineIdentifier || !userUuid) {
      return
    }
    const field = event.currentTarget.elements.namedItem('pin')
    const pin = field instanceof HTMLInputElement ? field.value : ''
    if (field instanceof HTMLInputElement) {
      field.value = ''
    }
    failure = undefined
    action = 'save'
    try {
      const { link: current } = await client.selectPlexTarget({ machineIdentifier, pin: pin || undefined, userUuid }, { signal })
      link = current
    } catch (error) {
      if (!signal.aborted) {
        // Plex errors may contain the submitted PIN or connection details; show only our own copy.
        switch (ConnectError.from(error).code) {
          case Code.InvalidArgument: {
            failure = m.plex_selection_invalid()
            break
          }
          case Code.FailedPrecondition: {
            failure = m.plex_selection_blocked()
            break
          }
          case Code.Unavailable: {
            failure = m.plex_selection_unreachable()
            break
          }
          default: {
            failure = m.plex_save_failed()
          }
        }
      }
    } finally {
      action = undefined
    }
  }

  const unlink = async () => {
    confirmUnlink = false
    failure = undefined
    action = 'unlink'
    try {
      await client.unlinkPlex({}, { signal })
      link = undefined
      targets = undefined
      targetsFailure = undefined
      machineIdentifier = ''
      userUuid = ''
    } catch {
      if (!signal.aborted) {
        failure = m.plex_unlink_failed()
      }
    } finally {
      action = undefined
    }
  }
</script>

<Panel description={m.plex_description()} title={m.nav_settings_plex()}>
  <div class="body">
    {#if action === 'load'}
      <p role="status">{m.plex_loading()}</p>
    {:else if loadFailed}
      <ErrorText>{m.plex_load_failed()}</ErrorText>
      <div><Button onclick={load}>{m.common_try_again()}</Button></div>
    {:else}
      <div class="row">
        <p role="status">{status}</p>
        <div class="actions">
          <Button disabled={busy} onclick={connect} variant={accountLinked ? 'default' : 'primary'}>
            {accountLinked ? m.plex_reconnect() : m.plex_connect()}
          </Button>
          {#if accountLinked}<Button disabled={busy} onclick={() => (confirmUnlink = true)}>{m.plex_unlink()}</Button>{/if}
        </div>
      </div>
      {#if action === 'signIn'}<p role="status">{m.plex_waiting()}</p>{/if}
      {#if action === 'list'}
        <p role="status">{m.plex_loading_targets()}</p>
      {:else if targetsFailure === Code.FailedPrecondition}
        <ErrorText>{m.plex_targets_sign_in_again()}</ErrorText>
      {:else if targetsFailure !== undefined}
        <ErrorText>{m.plex_targets_failed()}</ErrorText>
        <div><Button disabled={busy} onclick={loadTargets}>{m.common_try_again()}</Button></div>
      {:else if targets !== undefined}
        {#if targets.servers.length === 0}<p>{m.plex_no_servers()}</p>{/if}
        {#if targets.users.length === 0}<p>{m.plex_no_users()}</p>{/if}
        {#if targets.servers.length > 0 && targets.users.length > 0}
          <form onsubmit={save}>
            <fieldset disabled={busy}>
              <div class="choices">
                <SelectField
                  bind:value={machineIdentifier}
                  label={m.plex_server()}
                  options={[
                    { label: m.plex_select_server(), value: '' },
                    ...targets.servers.map((server) => ({ label: server.name, value: server.machineIdentifier })),
                  ]}
                />
                <SelectField
                  bind:value={userUuid}
                  label={m.plex_user()}
                  options={[{ label: m.plex_select_user(), value: '' }, ...targets.users.map((user) => ({ label: user.title, value: user.uuid }))]}
                />
              </div>
              {#if selectedUser?.protected}
                {#key selectedUser.uuid}
                  <div class="pin">
                    <label for="{id}-pin">{m.plex_pin()}</label>
                    <input id="{id}-pin" aria-describedby="{id}-pin-hint" autocomplete="off" inputmode="numeric" name="pin" type="password" />
                    <p id="{id}-pin-hint">{m.plex_pin_hint()}</p>
                  </div>
                {/key}
              {/if}
              <div><Button disabled={busy || !machineIdentifier || !userUuid} type="submit" variant="primary">{m.common_save()}</Button></div>
            </fieldset>
          </form>
        {/if}
      {/if}
      {#if failure !== undefined}<ErrorText>{failure}</ErrorText>{/if}
    {/if}
  </div>
</Panel>

<Dialog bind:open={confirmUnlink} title={m.plex_unlink_title()}>
  <p>{m.plex_unlink_description()}</p>
  {#snippet footer()}
    <Button onclick={() => (confirmUnlink = false)}>{m.common_cancel()}</Button>
    <Button onclick={unlink} variant="danger">{m.plex_unlink()}</Button>
  {/snippet}
</Dialog>

<style>
  .body {
    display: grid;
    gap: var(--s-4);
    padding: var(--s-5);
  }

  fieldset,
  .choices,
  .pin {
    display: grid;
    min-width: 0;
  }

  fieldset,
  .choices {
    gap: var(--s-4);
  }

  .choices {
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 200px), 1fr));
  }

  .pin {
    gap: 6px;
  }

  .pin label,
  .pin p {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .pin input {
    width: min(100%, 200px);
    height: 40px;
    padding: 0 var(--s-3);
    border: 1px solid var(--line);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    color: var(--text);
  }

  .row,
  .actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-3);
  }

  .row {
    justify-content: space-between;
  }
</style>
