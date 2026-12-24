<script lang="ts">
  import type { MessageInitShape } from '@bufbuild/protobuf'
  import type { Client } from '@connectrpc/connect'
  import { untrack } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type {
    SubtitleTranslationService,
    TranslationProvider,
    UpdateTranslationProviderRequestSchema,
  } from '@/gen/armadarr/v1/subtitle_translation_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    client: Client<typeof SubtitleTranslationService>
    onchange: () => void
    onclose: () => void
    provider: TranslationProvider
  }

  const { client, onchange, onclose, provider }: Props = $props()
  const initial = untrack(() => provider)
  let open = $state(true)
  let model = $state(initial.model)
  let apiKey = $state('')
  let saving = $state(false)
  let failure = $state<string>()

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const submit = async (request: MessageInitShape<typeof UpdateTranslationProviderRequestSchema>) => {
    saving = true
    try {
      await client.updateTranslationProvider(request)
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
    if (model.trim() === '') {
      failure = m.subtitle_translation_model_required()
      return
    }
    if (apiKey === '' ? !initial.hasApiKey : apiKey.trim() === '') {
      failure = m.subtitle_translation_key_required()
      return
    }
    await submit({
      apiKeyChange: apiKey === '' ? undefined : { case: 'apiKey', value: apiKey },
      kind: initial.kind,
      model: model.trim(),
    })
  }

  const clear = async () => {
    failure = undefined
    await submit({ apiKeyChange: { case: 'clearApiKey', value: {} }, kind: initial.kind })
  }
</script>

<Dialog bind:open title={m.sources_advanced_title({ name: initial.name })}>
  <fieldset disabled={saving}>
    <TextField autocomplete="off" label={m.subtitle_translation_model()} mono spellcheck={false} bind:value={model} />
    <TextField
      {...{ type: 'password' }}
      autocomplete="new-password"
      label={m.subtitle_settings_api_key()}
      placeholder={initial.hasApiKey ? m.download_clients_password_placeholder() : undefined}
      bind:value={apiKey}
    />
    <p class="note">{m.subtitle_translation_key_hint()}</p>
    {#if failure !== undefined}<ErrorText>{failure}</ErrorText>{/if}
  </fieldset>
  {#snippet footer()}
    {#if initial.hasApiKey}
      <span class="start">
        <Button disabled={saving} onclick={clear} title={m.subtitle_providers_clear_credentials_hint()} variant="ghost">
          {m.subtitle_translation_clear_key()}
        </Button>
      </span>
    {/if}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={saving} onclick={save} variant="primary">{m.common_save()}</Button>
  {/snippet}
</Dialog>

<style>
  fieldset {
    display: grid;
    min-width: 0;
    gap: var(--s-3);
  }

  .note {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .start {
    margin-right: auto;
  }
</style>
