<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import SegmentedControl from '@/components/ui/actions/segmented-control/segmented-control.svelte'
  import FileIcon from '@/components/ui/data-display/icons/file.svelte'
  import Magnet from '@/components/ui/data-display/icons/magnet.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import FileDrop from '@/components/ui/forms/file-drop/file-drop.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type { DownloadQueueService } from '@/gen/armadarr/v1/download_clients_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import { isMagnet, normalizeMagnet } from './magnet'

  interface Props {
    /** The enabled clients the torrent can go to. */
    clients: { label: string; value: number }[]
    downloadQueue: Client<typeof DownloadQueueService>
    onclose: () => void
  }

  const { clients, downloadQueue, onclose }: Props = $props()

  const maxFileBytes = 8 * 1024 * 1024
  const sources = $derived([
    { icon: Magnet, label: m.downloads_magnet_link(), value: 'magnet' },
    { icon: FileIcon, label: m.downloads_torrent_file(), value: 'file' },
  ] as const)

  let open = $state(true)
  let source = $state<'file' | 'magnet'>('magnet')
  let magnet = $state('')
  let file = $state<File | null>(null)
  let chosenClient = $state<number>()
  const clientId = $derived(chosenClient ?? clients[0]?.value ?? 0)
  let category = $state('')
  let categories = $state<string[]>([])
  let busy = $state(false)
  let error = $state<string>()

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  // Categories belong to the client, so each choice of client reads its own.
  $effect(() => {
    const id = clientId
    let stale = false
    categories = []
    category = ''
    error = undefined
    if (id === 0) {
      return
    }
    downloadQueue.listCategories({ clientId: id }).then(
      ({ categories: names }) => {
        if (!stale) {
          categories = names
        }
      },
      (error_: unknown) => {
        if (!stale) {
          error = connectMessage(error_)
        }
      }
    )
    return () => {
      stale = true
    }
  })

  const normalizedMagnet = $derived(normalizeMagnet(magnet))
  const magnetInvalid = $derived(normalizedMagnet !== '' && !isMagnet(normalizedMagnet))
  const magnetError = $derived.by(() => {
    if (!magnetInvalid) {
      return undefined
    }
    return /^https?:/i.test(normalizedMagnet) ? m.downloads_magnet_http() : m.downloads_magnet_invalid()
  })
  const ready = $derived(clientId !== 0 && (source === 'magnet' ? isMagnet(normalizedMagnet) : file !== null))

  const add = async () => {
    busy = true
    error = undefined
    try {
      await downloadQueue.addDownload({
        category,
        clientId,
        source:
          source === 'file' && file !== null
            ? { case: 'torrentFile', value: new Uint8Array(await file.arrayBuffer()) }
            : { case: 'magnetUri', value: normalizedMagnet },
      })
      const target = clients.find((client) => client.value === clientId)
      showToast(target === undefined ? m.downloads_added_to_client() : m.downloads_added_to({ client: target.label }))
      open = false
    } catch (error_) {
      error = connectMessage(error_)
    } finally {
      busy = false
    }
  }
</script>

<Dialog bind:open title={m.downloads_add_torrent()}>
  <SegmentedControl aria-label={m.downloads_source()} options={sources} bind:value={source} />
  {#if source === 'magnet'}
    <TextField
      autocomplete="off"
      error={magnetError}
      hint={m.downloads_magnet_hint()}
      label={m.downloads_magnet_link()}
      mono
      placeholder="magnet:?xt=urn:btih:…"
      spellcheck={false}
      bind:value={magnet}
    />
  {:else}
    <FileDrop accept=".torrent,application/x-bittorrent" bind:file hint={m.downloads_file_hint()} maxBytes={maxFileBytes} />
  {/if}
  <div class="two">
    <SelectField
      label={m.downloads_client()}
      options={clients.map(({ label, value }) => ({ label, value: String(value) }))}
      bind:value={() => (clientId === 0 ? undefined : String(clientId)), (value) => (chosenClient = Number(value ?? 0))}
    />
    <SelectField
      label={m.downloads_category()}
      options={[{ label: m.downloads_category_none(), value: '' }, ...categories.map((name) => ({ label: name, value: name }))]}
      bind:value={category}
    />
  </div>
  {#if error}<ErrorText>{error}</ErrorText>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={!ready || busy} onclick={add} variant="primary">{m.common_add()}</Button>
  {/snippet}
</Dialog>

<style>
  .two {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--s-3);
  }
</style>
