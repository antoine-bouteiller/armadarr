<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import CheckRow from '@/components/ui/forms/check-row/check-row.svelte'
  import type { RequestAdminService, RequestUser } from '@/gen/armadarr/v1/requests_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { dateTimeFormat } from '@/lib/i18n/format'
  import { m } from '@/lib/paraglide/messages'

  import { initials, sortedUsers } from './users'

  interface Props {
    client: Client<typeof RequestAdminService>
  }

  const { client }: Props = $props()

  let users = $state.raw<readonly RequestUser[]>()
  let usersFailure = $state<string>()
  let defaultApprove = $state<boolean>()
  let defaultIntent = $state<boolean>()
  let defaultFailure = $state<string>()
  let defaultWriteFailure = $state<string>()
  let loadingDefault = $state(false)
  let loadingUsers = $state(false)
  let busy = $state(false)
  let rowFailure = $state.raw<{ id: number; message: string }>()

  const loadUsers = async () => {
    loadingUsers = true
    try {
      const response = await client.listUsers({})
      users = sortedUsers(response.users)
      usersFailure = undefined
    } catch (error) {
      usersFailure = connectMessage(error)
    } finally {
      loadingUsers = false
    }
  }

  const loadDefault = async () => {
    loadingDefault = true
    try {
      const { defaults } = await client.getRequestDefaults({})
      defaultApprove = defaults?.autoApprove ?? false
      defaultFailure = undefined
    } catch (error) {
      defaultFailure = connectMessage(error)
    } finally {
      loadingDefault = false
    }
  }

  $effect(() => {
    void loadUsers()
    void loadDefault()
  })

  const setDefault = async (autoApprove: boolean) => {
    if (busy || loadingDefault || defaultFailure !== undefined) {
      return
    }
    busy = true
    defaultWriteFailure = undefined
    defaultIntent = autoApprove
    try {
      await client.updateRequestDefaults({ defaults: { autoApprove } })
      defaultApprove = autoApprove
      showToast(autoApprove ? m.users_toast_default_on() : m.users_toast_default_off())
    } catch (error) {
      defaultIntent = undefined
      defaultWriteFailure = connectMessage(error)
      await loadDefault()
    } finally {
      defaultIntent = undefined
      busy = false
    }
  }

  const setUser = async (user: RequestUser, autoApprove: boolean) => {
    if (busy || loadingUsers || usersFailure !== undefined) {
      return
    }
    busy = true
    rowFailure = undefined
    try {
      await client.updateUser({ autoApprove, id: user.id })
      users = users?.map((candidate) => (candidate.id === user.id ? { ...candidate, autoApprove } : candidate))
      showToast(autoApprove ? m.users_toast_user_on({ email: user.email }) : m.users_toast_user_off({ email: user.email }))
    } catch (error) {
      rowFailure = { id: user.id, message: connectMessage(error) }
    } finally {
      await loadUsers()
      busy = false
    }
  }

  const joined = (user: RequestUser) =>
    user.createdAt === undefined ? '' : dateTimeFormat({ dateStyle: 'medium' }).format(timestampDate(user.createdAt))
</script>

<svelte:head><title>{m.nav_page_title({ name: m.users_title() })}</title></svelte:head>

<div class="stack">
  <section aria-labelledby="new-users-title" class="panel">
    <div class="head">
      <h2 id="new-users-title">{m.users_new_title()}</h2>
      <p class="hint">{m.users_new_hint()}</p>
    </div>
    <div class="fields">
      {#if defaultApprove !== undefined}
        <fieldset disabled={busy || loadingDefault || defaultFailure !== undefined}>
          <CheckRow
            description={m.users_default_note()}
            title={m.users_default_label()}
            bind:checked={() => defaultIntent ?? defaultApprove ?? false, (checked) => void setDefault(checked)}
          />
        </fieldset>
      {:else if defaultFailure === undefined}
        <Skeleton width="60%" />
      {/if}
      {#if defaultWriteFailure !== undefined}<p class="error" role="alert">{defaultWriteFailure}</p>{/if}
      {#if defaultFailure !== undefined}
        <p class="error" role="alert">{m.users_default_unreadable()} {defaultFailure}</p>
        <span class="retry"><Button disabled={busy || loadingDefault} onclick={loadDefault} size="sm">{m.users_try_again()}</Button></span>
      {/if}
    </div>
  </section>

  <section aria-labelledby="users-title" class="panel">
    <div class="head">
      <h2 id="users-title">{m.users_title()}</h2>
      <p class="hint">{m.users_list_hint()}</p>
    </div>
    {#if usersFailure !== undefined}
      <div class="failure">
        <Banner>
          <p><b>{m.users_unreadable()}</b></p>
          <p>{usersFailure}</p>
        </Banner>
        <span class="retry"><Button disabled={busy || loadingUsers} onclick={loadUsers}>{m.users_try_again()}</Button></span>
      </div>
    {/if}
    {#if rowFailure !== undefined && !users?.some((user) => user.id === rowFailure?.id)}
      <div class="failure"><p class="error" role="alert">{rowFailure.message}</p></div>
    {/if}
    {#if users === undefined && usersFailure === undefined}
      <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
    {:else if users?.length === 0}
      <EmptyState title={m.users_empty_title()}>{m.users_empty_text()}</EmptyState>
    {:else if users !== undefined}
      <ul>
        {#each users as user (user.id)}
          <li class="user">
            <span aria-hidden="true" class="avatar">{initials(user.email)}</span>
            <div class="who">
              <b>{user.email}</b>
              <p>{m.users_joined({ count: user.requestCount, date: joined(user) })}</p>
              {#if rowFailure?.id === user.id}<p class="error" role="alert">{rowFailure.message}</p>{/if}
            </div>
            <label class="auto">
              <input
                aria-label={m.users_auto_approve_for({ email: user.email })}
                checked={user.autoApprove}
                disabled={busy || loadingUsers || usersFailure !== undefined}
                onclick={(event) => {
                  event.preventDefault()
                  void setUser(user, !user.autoApprove)
                }}
                type="checkbox"
              />
              {m.users_auto_approve()}
            </label>
          </li>
        {/each}
      </ul>
    {/if}
  </section>
</div>

<style>
  .stack {
    display: grid;
    gap: var(--s-5);
  }

  .panel {
    border: 1px solid var(--line);
    border-radius: var(--r-panel);
    background: var(--surface-1);
  }

  .head {
    padding: var(--s-4) var(--s-5);
  }

  h2 {
    font: var(--t-title3);
  }

  .hint {
    margin-top: var(--s-1);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .fields {
    display: grid;
    gap: var(--s-3);
    padding: 0 var(--s-5) var(--s-5);
  }

  fieldset {
    min-width: 0;
    margin: 0;
    padding: 0;
    border: 0;
  }

  .auto input {
    width: 16px;
    height: 16px;
    margin: 0;
    accent-color: var(--accent);
  }

  .auto input:disabled {
    opacity: 0.45;
  }

  .user {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s-3) var(--s-4);
    padding: var(--s-4) var(--s-5);
    border-top: 1px solid var(--line);
  }

  .avatar {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: 50%;
    background: var(--accent-soft);
    color: var(--accent-text);
    font: var(--t-caption);
  }

  .who {
    min-width: 0;
  }

  .who b {
    font: var(--t-subhead);
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .who p {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .who .error,
  .error {
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  .auto {
    display: inline-flex;
    align-items: center;
    gap: var(--s-2);
    color: var(--text-muted);
    font: var(--t-subhead);
    cursor: pointer;
  }

  .failure,
  .loading {
    display: grid;
    gap: var(--s-3);
    padding: 0 var(--s-5) var(--s-5);
  }

  .retry {
    justify-self: start;
  }
</style>
