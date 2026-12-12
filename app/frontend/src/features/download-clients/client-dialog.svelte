<script lang="ts">
  import { create } from '@bufbuild/protobuf'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import CheckRow from '@/components/ui/forms/check-row/check-row.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import { DownloadClientSchema, QbittorrentSettingsSchema } from '@/gen/armadarr/v1/download_clients_pb'
  import type { DownloadClient, DownloadClientService } from '@/gen/armadarr/v1/download_clients_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    /** The client to edit, or none to add one. */
    client?: DownloadClient
    clients: Client<typeof DownloadClientService>
    /** Called after a client was added, changed or deleted. */
    onchange: () => void
    open?: boolean
  }

  let { client, clients, onchange, open = $bindable(false) }: Props = $props()

  let name = $state('')
  let url = $state('')
  let username = $state('')
  let password = $state('')
  let movieCategory = $state('')
  let seriesCategory = $state('')
  let enabled = $state(true)
  let failure = $state<string>()
  let saving = $state(false)

  let confirming = $state(false)
  let deleteFailure = $state<string>()
  let deleting = $state(false)

  const stored = $derived(client?.settings.case === 'qbittorrent' ? client.settings.value : undefined)
  const valid = $derived(name.trim() !== '' && (url.trim().startsWith('http://') || url.trim().startsWith('https://')))

  // Counts openings and closings.
  // A request answered after a dismissal or a reopening belongs to an earlier opening.
  // It may refresh the list, never the dialog on screen.
  let opening = 0

  // Every opening starts from the client's stored values, never from an earlier edit.
  $effect(() => {
    opening += 1
    if (!open) {
      return
    }
    saving = false
    deleting = false
    name = client?.name ?? ''
    url = stored?.url ?? ''
    username = stored?.username ?? ''
    password = ''
    movieCategory = stored?.movieCategory ?? 'movies'
    seriesCategory = stored?.seriesCategory ?? 'tv'
    enabled = client?.enabled ?? true
    failure = undefined
  })

  const save = async () => {
    const mine = opening
    saving = true
    failure = undefined
    // A password left empty is omitted, so the server keeps the stored one.
    const settings = create(QbittorrentSettingsSchema, {
      movieCategory: movieCategory.trim(),
      password: password === '' ? undefined : password,
      seriesCategory: seriesCategory.trim(),
      url: url.trim(),
      username: username.trim(),
    })
    const next = create(DownloadClientSchema, {
      enabled,
      id: client?.id ?? 0,
      name: name.trim(),
      settings: { case: 'qbittorrent', value: settings },
    })
    try {
      await (client === undefined ? clients.createClient({ client: next }) : clients.updateClient({ client: next }))
      onchange()
      if (mine === opening) {
        open = false
      }
    } catch (error) {
      if (mine === opening) {
        failure = connectMessage(error)
      }
    } finally {
      if (mine === opening) {
        saving = false
      }
    }
  }

  const ask = () => {
    deleteFailure = undefined
    confirming = true
  }

  const remove = async () => {
    if (client === undefined) {
      return
    }
    const mine = opening
    deleting = true
    deleteFailure = undefined
    try {
      await clients.deleteClient({ clientId: client.id })
      onchange()
      if (mine === opening) {
        confirming = false
        open = false
      }
    } catch (error) {
      if (mine === opening) {
        deleteFailure = connectMessage(error)
      }
    } finally {
      if (mine === opening) {
        deleting = false
      }
    }
  }
</script>

<Dialog bind:open title={client === undefined ? m.download_clients_add_title() : m.download_clients_edit_named({ name: client.name })}>
  <TextField autocomplete="off" label={m.common_name()} bind:value={name} />
  <TextField
    autocomplete="off"
    hint={m.download_clients_url_hint()}
    label={m.download_clients_url()}
    mono
    placeholder="http://localhost:8080"
    spellcheck={false}
    bind:value={url}
  />
  <div class="fields">
    <TextField autocomplete="off" label={m.download_clients_username()} bind:value={username} />
    <!-- TextField has no `type` prop yet; the spread keeps the secret masked. -->
    <TextField
      {...{ type: 'password' }}
      autocomplete="new-password"
      label={m.download_clients_password()}
      placeholder={stored?.hasPassword ? m.download_clients_password_placeholder() : ''}
      bind:value={password}
    />
  </div>
  <div class="fields">
    <TextField label={m.download_clients_movie_category()} spellcheck={false} bind:value={movieCategory} />
    <TextField label={m.download_clients_series_category()} spellcheck={false} bind:value={seriesCategory} />
  </div>
  <p class="note">{m.download_clients_categories_note()}</p>
  <CheckRow title={m.download_clients_enabled()} bind:checked={enabled} />
  {#if failure}<p class="failure" role="alert">{failure}</p>{/if}
  {#snippet footer()}
    {#if client !== undefined}
      <span class="start"><Button onclick={ask} variant="ghost"><Trash size="sm" />{m.common_delete()}</Button></span>
    {/if}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={!valid || saving} onclick={save} variant="primary"
      >{client === undefined ? m.download_clients_add_client() : m.common_save()}</Button
    >
  {/snippet}
</Dialog>

<Dialog
  bind:open={confirming}
  closeButton={false}
  title={client === undefined ? m.download_clients_delete_title() : m.download_clients_delete_named({ name: client.name })}
>
  <p class="note">{m.download_clients_delete_note()}</p>
  {#if deleteFailure}<p class="failure" role="alert">{deleteFailure}</p>{/if}
  {#snippet footer()}
    <Button onclick={() => (confirming = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={deleting} onclick={remove} variant="danger">{m.common_delete()}</Button>
  {/snippet}
</Dialog>

<style>
  .fields {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--s-3);
  }

  .note {
    color: var(--text-muted);
    font: var(--t-footnote);
    letter-spacing: var(--t-footnote-track);
  }

  .failure {
    color: var(--fail);
    font: var(--t-footnote);
    letter-spacing: var(--t-footnote-track);
    overflow-wrap: anywhere;
  }

  .start {
    margin-right: auto;
  }

  @media (max-width: 640px) {
    .fields {
      grid-template-columns: 1fr;
    }
  }
</style>
