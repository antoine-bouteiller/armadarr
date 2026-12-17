<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import LoadFailure from '@/components/ui/feedback/load-failure/load-failure.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import CheckRow from '@/components/ui/forms/check-row/check-row.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { SubtitleTranslationService, TranslationSettings } from '@/gen/armadarr/v1/subtitle_translation_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { numberFormat } from '@/lib/i18n/format'
  import { m } from '@/lib/paraglide/messages'

  const { client }: { client: Client<typeof SubtitleTranslationService> } = $props()
  const maxPriority = 2_147_483_647 // The RPC stores priorities as int32.
  const priorityInput = { max: maxPriority, min: 0, type: 'number' }
  const id = $props.id()
  let settings = $state.raw<TranslationSettings>()
  let loadError = $state<unknown>()
  let loading = $state(false)
  let saving = $state(false)
  let google = $state('')
  let gemini = $state('')
  let model = $state('')
  let key = $state('')
  let clearKey = $state(false)
  let saveError = $state<unknown>()
  let validation = $state<'duplicate' | 'key' | 'priority' | 'required'>()

  const apply = (value: TranslationSettings | undefined) => {
    if (value === undefined) {
      throw new Error('Translation settings missing from the response')
    }
    settings = value
    google = String(value.googleWebPriority)
    gemini = String(value.geminiPriority)
    model = value.geminiModel
    key = ''
    clearKey = false
  }

  const load = async (signal?: AbortSignal) => {
    loading = true
    try {
      const response = await client.getTranslationSettings({}, { signal })
      apply(response.settings)
      loadError = undefined
    } catch (error) {
      if (!signal?.aborted) {
        loadError = error
      }
    } finally {
      loading = false
    }
  }

  $effect(() => {
    const controller = new AbortController()
    void load(controller.signal)
    return () => controller.abort()
  })

  const parsePriority = (text: string) => {
    const priority = Number(text)
    return text !== '' && Number.isInteger(priority) && priority >= 0 && priority <= maxPriority ? priority : undefined
  }

  const save = async () => {
    const googleWebPriority = parsePriority(google)
    const geminiPriority = parsePriority(gemini)
    const geminiModel = model.trim()
    const replacementKey = key === '' ? undefined : key.trim()
    // Presence matters: undefined keeps the latest key, and an empty string clears it.
    const geminiApiKey = clearKey ? '' : replacementKey
    saveError = undefined
    validation = undefined
    if (googleWebPriority === undefined || geminiPriority === undefined) {
      validation = 'priority'
      return
    }
    if (geminiPriority > 0 && geminiPriority === googleWebPriority) {
      validation = 'duplicate'
      return
    }
    if (geminiPriority > 0 && (!geminiModel || !(geminiApiKey ?? settings?.geminiApiKeySet))) {
      validation = 'required'
      return
    }
    if (!clearKey && geminiApiKey === '') {
      validation = 'key'
      return
    }
    saving = true
    try {
      const response = await client.updateTranslationSettings({ geminiApiKey, geminiModel, geminiPriority, googleWebPriority })
      apply(response.settings)
      showToast(m.subtitle_translation_saved())
    } catch (error) {
      saveError = error
    } finally {
      saving = false
    }
  }
</script>

<Panel description={m.subtitle_translation_description()} title={m.subtitle_translation_title()}>
  {#snippet actions()}
    <Button disabled={settings === undefined || saving} onclick={save} size="sm" variant="primary">{m.common_save()}</Button>
  {/snippet}
  <div class="body">
    {#if loadError !== undefined}
      <LoadFailure detail={connectMessage(loadError)} disabled={loading} onretry={() => load()} title={m.subtitle_translation_load_failed()} />
    {:else if settings === undefined}
      <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
    {:else}
      <fieldset aria-labelledby="{id}-google" disabled={saving}>
        <h3 id="{id}-google">Google Translate web</h3>
        <TextField {...priorityInput} label={m.subtitle_settings_priority()} bind:value={google} />
      </fieldset>
      <fieldset aria-labelledby="{id}-gemini" disabled={saving}>
        <h3 id="{id}-gemini">Gemini</h3>
        <div class="fields">
          <TextField {...priorityInput} label={m.subtitle_settings_priority()} bind:value={gemini} />
          <TextField autocomplete="off" label={m.subtitle_translation_model()} mono spellcheck={false} bind:value={model} />
          <TextField
            {...{ disabled: clearKey, type: 'password' }}
            autocomplete="new-password"
            label={m.subtitle_settings_api_key()}
            placeholder={settings.geminiApiKeySet && !clearKey ? m.download_clients_password_placeholder() : undefined}
            bind:value={key}
          />
        </div>
        <p class="note">{m.subtitle_translation_key_hint()}</p>
        {#if settings.geminiApiKeySet}
          <CheckRow title={m.subtitle_translation_remove_key()} bind:checked={clearKey} />
        {/if}
      </fieldset>
      {#if validation === 'priority'}
        <ErrorText>{m.subtitle_translation_priority_invalid({ max: numberFormat().format(maxPriority) })}</ErrorText>
      {:else if validation === 'duplicate'}
        <ErrorText>{m.subtitle_translation_duplicate_priorities()}</ErrorText>
      {:else if validation === 'required'}
        <ErrorText>{m.subtitle_translation_gemini_required()}</ErrorText>
      {:else if validation === 'key'}
        <ErrorText>{m.subtitle_translation_key_blank()}</ErrorText>
      {:else if saveError !== undefined}
        <ErrorText>{connectMessage(saveError)}</ErrorText>
      {/if}
    {/if}
  </div>
</Panel>

<style>
  .body,
  .loading,
  fieldset,
  .fields {
    display: grid;
    min-width: 0;
    gap: var(--s-3);
  }

  .body {
    padding: var(--s-5);
    container-type: inline-size;
  }

  h3 {
    font: var(--t-subhead);
    font-weight: 600;
  }

  .fields {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .note {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  @container (max-width: 560px) {
    .fields {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
