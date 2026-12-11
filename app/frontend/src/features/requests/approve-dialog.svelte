<script lang="ts" module>
  export interface Placement {
    qualityProfileId: number
    rootFolderId: number
  }
</script>

<script lang="ts">
  import type { Client } from '@connectrpc/connect'
  import { untrack } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type { LibraryMediaKind, LibrarySettingsService } from '@/gen/armadarr/v1/library_pb'
  import type { ProfileService } from '@/gen/armadarr/v1/profiles_pb'
  import type { TitlePlacement } from '@/gen/armadarr/v1/requests_pb'
  import { m } from '@/lib/paraglide/messages'

  import PlacementFields from './placement-fields.svelte'

  interface Props {
    kind: LibraryMediaKind
    onclose: () => void
    /** Resolves to the failure message, or nothing once the request was approved. */
    onsubmit: (placement: Placement) => Promise<string | undefined>
    /** Where the title goes unless the admin chooses otherwise. */
    placement: TitlePlacement
    profiles: Client<typeof ProfileService>
    requester: string
    settings: Client<typeof LibrarySettingsService>
    /** The request in a sentence. */
    what: string
  }

  const { kind, onclose, onsubmit, placement, profiles, requester, settings, what }: Props = $props()

  let open = $state(true)
  let busy = $state(false)
  let error = $state<string>()
  let rootFolder = $state(untrack(() => String(placement.rootFolderId)))
  let profile = $state(untrack(() => String(placement.qualityProfileId)))

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const submit = async () => {
    if (busy) {
      return
    }
    busy = true
    error = await onsubmit({ qualityProfileId: Number(profile), rootFolderId: Number(rootFolder) })
    busy = false
    if (error === undefined) {
      open = false
    }
  }
</script>

<Dialog title={m.requests_approve_title({ what })} bind:open>
  <p class="note">{m.requests_approve_note({ requester })}</p>
  <PlacementFields {kind} {profiles} retryable {settings} bind:profile bind:rootFolder />
  {#if error !== undefined}<p class="error" role="alert">{error}</p>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={busy} onclick={submit} variant="primary">{m.requests_approve()}</Button>
  {/snippet}
</Dialog>

<style>
  .note {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .error {
    margin-top: var(--s-3);
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }
</style>
