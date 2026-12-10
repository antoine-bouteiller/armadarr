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

  const options = [
    { label: 'Hardlink', value: 'hardlink' },
    { label: 'Copy', value: 'copy' },
  ]

  let importMode = $state<string>()
  let loadFailure = $state<string>()
  let saveFailure = $state<string>()

  const load = async () => {
    try {
      const { mediaManagement } = await settings.getMediaManagement({})
      importMode = mediaManagement?.importMode || 'hardlink'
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
  const change = (value: string) => {
    importMode = value
    saving = saving.then(async () => {
      saveFailure = undefined
      try {
        await settings.updateMediaManagement({ mediaManagement: { importMode: value } })
        showToast('Saved')
      } catch (error) {
        saveFailure = connectMessage(error)
        await load()
      }
    })
  }
</script>

<Panel title="Importing">
  {#if loadFailure !== undefined}
    <div class="notice">
      <Banner>
        <p><b>The import mode could not be loaded.</b></p>
        <p>{loadFailure}</p>
      </Banner>
      <span class="retry"><Button onclick={load}>Try again</Button></span>
    </div>
  {:else if importMode === undefined}
    <div aria-busy="true" class="notice"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else}
    <div class="fields">
      <SelectField label="Import mode" {options} bind:value={() => importMode ?? 'hardlink', change} />
      <p class="hint">
        Hardlink publishes without using more space and fails the import when the library is on another filesystem. Copy always works.
      </p>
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
    gap: var(--s-2);
    padding: var(--s-4) var(--s-5) var(--s-5);
  }

  .hint {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .error {
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }
</style>
