<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import { untrack } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import CheckRow from '@/components/ui/forms/check-row/check-row.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type { SubtitleProvider, SubtitleProvidersService } from '@/gen/armadarr/v1/subtitle_providers_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    account?: SubtitleProvider
    client: Client<typeof SubtitleProvidersService>
    nextPriority: number
    onchange: (run: () => Promise<void>) => Promise<void>
    open: boolean
  }

  let { account, client, nextPriority, onchange, open = $bindable() }: Props = $props()
  const initial = untrack(() => account)
  const kinds = [
    { label: 'OpenSubtitles.com', value: 'opensubtitlescom' },
    { label: 'Subvault', value: 'gestdown' },
  ]
  let kind = $state(initial?.kind ?? 'opensubtitlescom')
  let name = $state(initial?.name ?? '')
  let priority = $state(String(initial?.priority ?? untrack(() => nextPriority)))
  let enabled = $state(initial?.enabled ?? false)
  let useHash = $state(initial?.useHash ?? true)
  let apiKey = $state('')
  let username = $state('')
  let password = $state('')
  let saving = $state(false)
  let confirming = $state(false)
  let validation = $state<'credentials' | 'priority'>()
  let failure = $state<unknown>()
  let deleteFailure = $state<unknown>()

  const save = async () => {
    const value = Number(priority)
    const hasInput = kind === 'opensubtitlescom' && (apiKey !== '' || username !== '' || password !== '')
    failure = undefined
    validation = undefined
    if (!Number.isInteger(value) || value < 1 || value > 50) {
      validation = 'priority'
      return
    }
    if (hasInput && ![apiKey, username, password].every((field) => field.trim() !== '')) {
      validation = 'credentials'
      return
    }
    const next = {
      credentials: hasInput ? { apiKey, password, username: username.trim() } : undefined,
      enabled,
      name: name.trim(),
      priority: value,
      useHash: kind === 'opensubtitlescom' && useHash,
    }
    saving = true
    try {
      await onchange(async () => {
        if (initial === undefined) {
          await client.createSubtitleProvider({ ...next, kind })
          showToast(m.subtitle_providers_added({ name: next.name }))
        } else {
          await client.updateSubtitleProvider({ ...next, id: initial.id })
          showToast(m.subtitle_providers_saved({ name: next.name }))
        }
      })
      open = false
    } catch (error) {
      failure = error
    } finally {
      saving = false
    }
  }

  const remove = async () => {
    if (initial === undefined) {
      return
    }
    saving = true
    deleteFailure = undefined
    try {
      await onchange(async () => {
        await client.deleteSubtitleProvider({ id: initial.id })
        showToast(m.subtitle_providers_deleted({ name: initial.name }))
      })
      open = false
    } catch (error) {
      deleteFailure = error
    } finally {
      saving = false
    }
  }
</script>

<Dialog bind:open title={initial === undefined ? m.subtitle_providers_add_title() : m.subtitle_providers_edit_named({ name: initial.name })}>
  <fieldset disabled={saving}>
    <fieldset disabled={initial !== undefined}>
      <SelectField label={m.subtitle_providers_kind()} options={kinds} bind:value={kind} />
    </fieldset>
    <div class="fields">
      <TextField autocomplete="off" label={m.common_name()} bind:value={name} />
      <TextField
        {...{ max: 50, min: 1, type: 'number' }}
        error={validation === 'priority' ? m.subtitle_providers_priority_range() : undefined}
        hint={m.subtitle_providers_priority_range()}
        label={m.subtitle_settings_priority()}
        bind:value={priority}
      />
    </div>
    {#if kind === 'opensubtitlescom'}
      {@const stored = initial?.hasCredentials ? m.download_clients_password_placeholder() : undefined}
      <TextField
        {...{ type: 'password' }}
        autocomplete="new-password"
        label={m.subtitle_settings_api_key()}
        placeholder={stored}
        bind:value={apiKey}
      />
      <div class="fields">
        <TextField autocomplete="off" label={m.download_clients_username()} bind:value={username} />
        <TextField
          {...{ type: 'password' }}
          autocomplete="new-password"
          label={m.download_clients_password()}
          placeholder={stored}
          bind:value={password}
        />
      </div>
      <p class="note">{m.subtitle_providers_credentials_hint()}</p>
      {#if validation === 'credentials'}<ErrorText>{m.subtitle_providers_credentials_complete()}</ErrorText>{/if}
      <CheckRow description={m.subtitle_providers_hash_description()} title={m.subtitle_providers_hash()} bind:checked={useHash} />
    {/if}
    <CheckRow description={m.subtitle_providers_enabled_description()} title={m.subtitle_providers_enabled()} bind:checked={enabled} />
    {#if failure !== undefined}<ErrorText>{connectMessage(failure)}</ErrorText>{/if}
  </fieldset>
  {#snippet footer()}
    {#if initial !== undefined}
      <span class="start"
        ><Button disabled={saving} onclick={() => (confirming = true)} variant="ghost"><Trash size="sm" />{m.common_delete()}</Button></span
      >
    {/if}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={saving || name.trim() === ''} onclick={save} variant="primary">
      {initial === undefined ? m.subtitle_providers_add() : m.common_save()}
    </Button>
  {/snippet}
</Dialog>

{#if initial !== undefined}
  <Dialog bind:open={confirming} closeButton={false} title={m.subtitle_providers_delete_named({ name: initial.name })}>
    <p>{m.subtitle_providers_delete_description()}</p>
    {#if deleteFailure !== undefined}<ErrorText>{connectMessage(deleteFailure)}</ErrorText>{/if}
    {#snippet footer()}
      <Button onclick={() => (confirming = false)} variant="ghost">{m.common_cancel()}</Button>
      <Button disabled={saving} onclick={remove} variant="danger">{m.common_delete()}</Button>
    {/snippet}
  </Dialog>
{/if}

<style>
  fieldset,
  .fields {
    display: grid;
    min-width: 0;
    gap: var(--s-3);
  }

  .fields {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .note {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .start {
    margin-inline-end: auto;
  }
</style>
