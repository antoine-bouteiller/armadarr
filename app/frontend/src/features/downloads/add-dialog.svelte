<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import SegmentedControl from '@/components/ui/actions/segmented-control/segmented-control.svelte'
  import FileIcon from '@/components/ui/data-display/icons/file.svelte'
  import Magnet from '@/components/ui/data-display/icons/magnet.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import FileDrop from '@/components/ui/forms/file-drop/file-drop.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type { DownloadQueueService } from '@/gen/armadarr/v1/download_clients_pb'

  import ErrorText from './error-text.svelte'
  import { isMagnet } from './magnet'
  import { errorMessage } from './request'

  interface Props {
    /** The enabled clients the torrent can go to. */
    clients: { label: string; value: number }[]
    downloadQueue: Client<typeof DownloadQueueService>
    onclose: () => void
  }

  const { clients, downloadQueue, onclose }: Props = $props()

  const maxFileBytes = 8 * 1024 * 1024
  const sources = [
    { icon: Magnet, label: 'Magnet link', value: 'magnet' },
    { icon: FileIcon, label: 'Torrent file', value: 'file' },
  ] as const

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
          error = errorMessage(error_)
        }
      }
    )
    return () => {
      stale = true
    }
  })

  const trimmedMagnet = $derived(magnet.trim())
  const magnetInvalid = $derived(trimmedMagnet !== '' && !isMagnet(trimmedMagnet))
  const magnetError = $derived.by(() => {
    if (!magnetInvalid) {
      return undefined
    }
    return /^https?:/i.test(trimmedMagnet)
      ? "HTTP links aren't accepted. Download the .torrent file and add that instead."
      : 'This isn’t a magnet link with an xt=urn:btih: or urn:btmh: parameter.'
  })
  const ready = $derived(clientId !== 0 && (source === 'magnet' ? isMagnet(trimmedMagnet) : file !== null))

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
            : { case: 'magnetUri', value: trimmedMagnet },
      })
      showToast(`Added to ${clients.find((client) => client.value === clientId)?.label ?? 'the client'}`)
      open = false
    } catch (error_) {
      error = errorMessage(error_)
    } finally {
      busy = false
    }
  }
</script>

<Dialog bind:open title="Add torrent">
  <SegmentedControl aria-label="Source" options={sources} bind:value={source} />
  {#if source === 'magnet'}
    <TextField
      autocomplete="off"
      error={magnetError}
      hint="One link"
      label="Magnet link"
      mono
      placeholder="magnet:?xt=urn:btih:…"
      spellcheck={false}
      bind:value={magnet}
    />
  {:else}
    <FileDrop accept=".torrent,application/x-bittorrent" bind:file hint="8 MiB at most" maxBytes={maxFileBytes} />
  {/if}
  <div class="two">
    <SelectField
      label="Client"
      options={clients.map(({ label, value }) => ({ label, value: String(value) }))}
      bind:value={() => (clientId === 0 ? undefined : String(clientId)), (value) => (chosenClient = Number(value ?? 0))}
    />
    <SelectField
      label="Category"
      options={[{ label: 'None', value: '' }, ...categories.map((name) => ({ label: name, value: name }))]}
      bind:value={category}
    />
  </div>
  {#if error}<ErrorText>{error}</ErrorText>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">Cancel</Button>
    <Button disabled={!ready || busy} onclick={add} variant="primary">Add</Button>
  {/snippet}
</Dialog>

<style>
  .two {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--s-3);
  }
</style>
