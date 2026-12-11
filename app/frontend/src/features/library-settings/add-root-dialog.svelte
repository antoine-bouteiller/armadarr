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
  import { m } from '@/lib/paraglide/messages'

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
      showToast(m.library_settings_root_folder_added({ path: rootFolder?.path ?? path.trim() }))
      onadded()
      open = false
    } catch (error) {
      failure = connectMessage(error)
    } finally {
      adding = false
    }
  }
</script>

<Dialog bind:open title={m.library_settings_root_folder_add()}>
  <SegmentedControl
    aria-label={m.library_settings_media_kind()}
    options={[
      { icon: Film, label: m.library_settings_movies(), value: 'movie' },
      { icon: Tv, label: m.library_settings_series(), value: 'series' },
    ]}
    bind:value={kind}
  />
  <TextField
    autocomplete="off"
    error={failure}
    hint={m.library_settings_path_hint()}
    label={m.library_settings_path()}
    mono
    placeholder={kind === 'movie' ? '/mnt/media/library/movies' : '/mnt/media/library/series'}
    spellcheck={false}
    bind:value={path}
  />
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={path.trim() === '' || adding} onclick={add} variant="primary">{m.library_settings_root_folder_add()}</Button>
  {/snippet}
</Dialog>
