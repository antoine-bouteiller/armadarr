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
  const wasAnonymous = initial.hasCredentials && initial.username === ''
  let open = $state(true)
  let useHash = $state(settings?.case === 'openSubtitlesCom' ? settings.value.useHash : true)
  let anonymous = $state(wasAnonymous)
  let apiKey = $state('')
  let username = $state(initial.username)
  let password = $state('')
  let saving = $state(false)
  let failure = $state<string>()

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const submit = async (request: MessageInitShape<typeof UpdateSubtitleProviderRequestSchema>) => {
    saving = true
    try {
      await client.updateSubtitleProvider(request)
      onchange()
      open = false
    } catch (error) {
      failure = connectMessage(error)
    } finally {
      saving = false
    }
  }

  const save = async () => {
    failure = undefined
    let credentialChange: MessageInitShape<typeof UpdateSubtitleProviderRequestSchema>['credentialChange'] = undefined
    const modeChanged = anonymous !== wasAnonymous
    if (anonymous) {
      if (modeChanged || apiKey !== '') {
        if (apiKey.trim() === '') {
          failure = m.subtitle_providers_api_key_required()
          return
        }
        credentialChange = { case: 'credentials', value: { apiKey, password: '', username: '' } }
      }
    } else if (modeChanged || apiKey !== '' || password !== '' || username.trim() !== initial.username) {
      if (![apiKey, username, password].every((field) => field.trim() !== '')) {
        failure = m.subtitle_providers_credentials_complete()
        return
      }
      credentialChange = { case: 'credentials', value: { apiKey, password, username: username.trim() } }
    }
    await submit({
      credentialChange,
      id: initial.id,
      settings: useHash === settings?.value?.useHash ? undefined : { kind: { case: 'openSubtitlesCom', value: { useHash } } },
    })
  }

  const clear = async () => {
    failure = undefined
    await submit({ credentialChange: { case: 'clearCredentials', value: {} }, id: initial.id })
  }
</script>

<Dialog bind:open title={m.sources_advanced_title({ name: initial.name })}>
  <fieldset disabled={saving}>
    <CheckRow description={m.subtitle_providers_anonymous_description()} title={m.subtitle_providers_anonymous()} bind:checked={anonymous} />
    <TextField {...{ type: 'password' }} autocomplete="new-password" label={m.subtitle_settings_api_key()} placeholder={stored} bind:value={apiKey} />
    {#if !anonymous}
      <div class="fields">
        <TextField autocomplete="off" label={m.download_clients_username()} bind:value={username} />
        <TextField
          {...{ type: 'password' }}
          autocomplete="new-password"
          label={m.download_clients_password()}
          placeholder={wasAnonymous ? undefined : stored}
          bind:value={password}
        />
      </div>
    {/if}
    <p class="note">{m.subtitle_providers_credentials_hint()}</p>
    <CheckRow description={m.subtitle_providers_hash_description()} title={m.subtitle_providers_hash()} bind:checked={useHash} />
    {#if failure !== undefined}<ErrorText>{failure}</ErrorText>{/if}
  </fieldset>
  {#snippet footer()}
    {#if initial.hasCredentials}
      <span class="start">
        <Button disabled={saving} onclick={clear} title={m.subtitle_providers_clear_credentials_hint()} variant="ghost"
          >{m.subtitle_providers_clear_credentials()}</Button
        >
      </span>
    {/if}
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

  .start {
    margin-right: auto;
  }
</style>
