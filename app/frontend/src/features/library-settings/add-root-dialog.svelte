<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import SegmentedControl from '@/components/ui/actions/segmented-control/segmented-control.svelte'
  import Film from '@/components/ui/data-display/icons/film.svelte'
  import Tv from '@/components/ui/data-display/icons/tv.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import { connectMessage } from '@/features/issues/connect-message'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import type { LibrarySettingsService } from '@/gen/armadarr/v1/library_pb'

  interface Props {
    /** Called after the root folder was added. */
    onadded: () => void
    onclose: () => void
    settings: Client<typeof LibrarySettingsService>
  }

  const { onadded, onclose, settings }: Props = $props()

  let open = $state(true)
  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  let kind = $state<'movie' | 'series'>('movie')
  let path = $state('')
  let failure = $state<string>()
  let adding = $state(false)

  const add = async () => {
    adding = true
    failure = undefined
    try {
      const { rootFolder } = await settings.addRootFolder({
        mediaKind: kind === 'movie' ? LibraryMediaKind.MOVIE : LibraryMediaKind.SERIES,
        path: path.trim(),
      })
      showToast(`Added ${rootFolder?.path ?? path.trim()}. The scan adds its titles.`)
      onadded()
      open = false
    } catch (error) {
      failure = connectMessage(error)
    } finally {
      adding = false
    }
  }
</script>

<Dialog bind:open title="Add root folder">
  <SegmentedControl
    aria-label="Media kind"
    options={[
      { icon: Film, label: 'Movies', value: 'movie' },
      { icon: Tv, label: 'Series', value: 'series' },
    ]}
    bind:value={kind}
  />
  <TextField
    autocomplete="off"
    error={failure}
    hint="An absolute path the server can write to. Every folder inside becomes a title."
    label="Path"
    mono
    placeholder={kind === 'movie' ? '/mnt/media/library/movies' : '/mnt/media/library/series'}
    spellcheck={false}
    bind:value={path}
  />
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">Cancel</Button>
    <Button disabled={path.trim() === '' || adding} onclick={add} variant="primary">Add root folder</Button>
  {/snippet}
</Dialog>
