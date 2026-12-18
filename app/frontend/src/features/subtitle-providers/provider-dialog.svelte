<script lang="ts">
  import type { MessageInitShape } from '@bufbuild/protobuf'
  import type { Client } from '@connectrpc/connect'
  import { untrack } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import CheckRow from '@/components/ui/forms/check-row/check-row.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type { SubtitleProvider, SubtitleProvidersService, UpdateSubtitleProviderRequestSchema } from '@/gen/armadarr/v1/subtitle_providers_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    client: Client<typeof SubtitleProvidersService>
    onchange: () => void
    onclose: () => void
    provider: SubtitleProvider
  }

  const { client, onchange, onclose, provider }: Props = $props()
  const initial = untrack(() => provider)
  const settings = initial.settings?.kind
  const stored = $derived(initial.hasCredentials ? m.download_clients_password_placeholder() : undefined)
  let open = $state(true)
  let useHash = $state(settings?.case === 'openSubtitlesCom' ? settings.value.useHash : true)
  let apiKey = $state('')
  let username = $state(initial.username)
  let password = $state('')
  let clearCredentials = $state(false)
  let saving = $state(false)
  let failure = $state<string>()

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const save = async () => {
    failure = undefined
    let credentialChange: MessageInitShape<typeof UpdateSubtitleProviderRequestSchema>['credentialChange'] = undefined
    if (clearCredentials) {
      credentialChange = { case: 'clearCredentials', value: {} }
    } else if (apiKey !== '' || password !== '' || username.trim() !== initial.username) {
      if (![apiKey, username, password].every((field) => field.trim() !== '')) {
        failure = m.subtitle_providers_credentials_complete()
        return
      }
      credentialChange = { case: 'credentials', value: { apiKey, password, username: username.trim() } }
    }
    saving = true
    try {
      await client.updateSubtitleProvider({
        credentialChange,
        id: initial.id,
        settings: useHash === settings?.value?.useHash ? undefined : { kind: { case: 'openSubtitlesCom', value: { useHash } } },
      })
      onchange()
      open = false
    } catch (error) {
      failure = connectMessage(error)
    } finally {
      saving = false
    }
  }
</script>

<Dialog bind:open title={m.sources_advanced_title({ name: initial.name })}>
  <fieldset disabled={saving}>
    <fieldset disabled={clearCredentials}>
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
    </fieldset>
    {#if initial.hasCredentials}
      <CheckRow
        bind:checked={clearCredentials}
        description={m.subtitle_providers_clear_credentials_hint()}
        title={m.subtitle_providers_clear_credentials()}
      />
    {/if}
    <CheckRow description={m.subtitle_providers_hash_description()} title={m.subtitle_providers_hash()} bind:checked={useHash} />
    {#if failure !== undefined}<ErrorText>{failure}</ErrorText>{/if}
  </fieldset>
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={saving} onclick={save} variant="primary">{m.common_save()}</Button>
  {/snippet}
</Dialog>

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
</style>
