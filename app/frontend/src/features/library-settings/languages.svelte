<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { connectMessage } from '@/features/issues/connect-message'
  import type { LibrarySettingsService } from '@/gen/armadarr/v1/library_pb'

  interface Props {
    settings: Client<typeof LibrarySettingsService>
  }

  const { settings }: Props = $props()

  const names = new Intl.DisplayNames(['en'], { type: 'language' })

  let draft = $state.raw<{ foreign: string; native: string }>()
  let offered = $state.raw<readonly string[]>([])
  let loadFailure = $state<string>()
  let saveFailure = $state<string>()

  const load = async () => {
    try {
      const { languages, offered: codes } = await settings.getLanguages({})
      draft = { foreign: languages?.foreign ?? 'en', native: languages?.native ?? 'en' }
      offered = codes
      loadFailure = undefined
    } catch (error) {
      loadFailure = connectMessage(error)
    }
  }

  $effect(() => {
    void load()
  })

  // One save at a time, so that the last change is the one the server keeps.
  let saving = Promise.resolve()
  const change = (apply: (next: { foreign: string; native: string }) => void) => {
    if (draft === undefined) {
      return
    }
    const next = { ...draft }
    apply(next)
    draft = next
    saving = saving.then(async () => {
      saveFailure = undefined
      try {
        await settings.updateLanguages({ languages: next })
        showToast('Saved')
      } catch (error) {
        saveFailure = connectMessage(error)
        await load()
      }
    })
  }

  const options = $derived(offered.map((code) => ({ label: names.of(code) ?? code, value: code })))
</script>

<Panel title="Languages">
  {#if loadFailure !== undefined}
    <div class="notice">
      <Banner>
        <p><b>The languages could not be loaded.</b></p>
        <p>{loadFailure}</p>
      </Banner>
      <span class="retry"><Button onclick={load}>Try again</Button></span>
    </div>
  {:else if draft === undefined}
    <div aria-busy="true" class="notice"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else}
    <div class="fields">
      <p class="hint">Every title is wanted in its original audio.</p>
      <div class="two">
        <div class="field">
          <SelectField
            label="Native language"
            {options}
            bind:value={() => draft?.native ?? 'en', (value) => change((next) => (next.native = value))}
          />
          <p class="hint">Titles originally in it get their details in it, and only forced subtitles.</p>
        </div>
        <div class="field">
          <SelectField
            label="Foreign language"
            {options}
            bind:value={() => draft?.foreign ?? 'en', (value) => change((next) => (next.foreign = value))}
          />
          <p class="hint">Every other title gets its details and full subtitles in it.</p>
        </div>
      </div>
      {#if saveFailure !== undefined}<p class="error" role="alert">{saveFailure}</p>{/if}
    </div>
  {/if}
</Panel>

<style>
  .notice {
    display: grid;
    gap: var(--s-3);
    padding: var(--s-5);
  }

  .retry {
    justify-self: start;
  }

  .fields {
    display: grid;
    gap: var(--s-4);
    padding: var(--s-4) var(--s-5) var(--s-5);
  }

  .field {
    display: grid;
    gap: var(--s-2);
    align-content: start;
  }

  .hint {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .two {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--s-3);
  }

  .error {
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  @media (max-width: 640px) {
    .two {
      grid-template-columns: 1fr;
    }
  }
</style>
