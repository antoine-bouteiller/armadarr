<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import type { LibrarySettingsService, RootFolder } from '@/gen/armadarr/v1/library_pb'
  import { ProfileMediaKind } from '@/gen/armadarr/v1/profiles_pb'
  import type { ProfileService, QualityProfileSummary } from '@/gen/armadarr/v1/profiles_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    kind: LibraryMediaKind
    profile: string
    profiles: Client<typeof ProfileService>
    retryable?: boolean
    rootFolder: string
    settings: Client<typeof LibrarySettingsService>
  }

  let { kind, profile = $bindable(), profiles, retryable = false, rootFolder = $bindable(), settings }: Props = $props()

  let roots = $state.raw<readonly RootFolder[]>([])
  let qualityProfiles = $state.raw<readonly QualityProfileSummary[]>([])
  let choicesFailure = $state<string>()
  let loading = $state(false)

  const load = async () => {
    loading = true
    const mediaKind = kind === LibraryMediaKind.SERIES ? ProfileMediaKind.SERIES : ProfileMediaKind.MOVIE
    try {
      const [folders, choices] = await Promise.all([settings.listRootFolders({}), profiles.listQualityProfiles({ mediaKind })])
      roots = folders.rootFolders
      qualityProfiles = choices.profiles
      choicesFailure = undefined
    } catch (error) {
      choicesFailure = connectMessage(error)
    } finally {
      loading = false
    }
  }

  $effect(() => {
    void load()
  })

  const withFallback = (options: { label: string; value: string }[], value: string, label: string) =>
    options.some((option) => option.value === value) ? options : [...options, { label, value }]

  const rootOptions = $derived(
    withFallback(
      roots.filter((root) => root.mediaKind === kind).map((root) => ({ label: root.path, value: String(root.id) })),
      rootFolder,
      m.title_request_root_fallback({ id: rootFolder })
    )
  )
  const profileOptions = $derived(
    withFallback(
      qualityProfiles.map((candidate) => ({ label: candidate.name, value: String(candidate.id) })),
      profile,
      m.library_profile_fallback({ profile })
    )
  )
</script>

<div class="placement">
  <SelectField label={m.title_request_root_folder()} options={rootOptions} bind:value={rootFolder} />
  <SelectField label={m.library_quality_profile()} options={profileOptions} bind:value={profile} />
</div>
{#if choicesFailure !== undefined}
  <p class="error" role="alert">{m.title_request_choices_failed({ error: choicesFailure })}</p>
  {#if retryable}<Button disabled={loading} onclick={load} size="sm">{m.requests_try_again()}</Button>{/if}
{/if}

<style>
  .placement {
    display: grid;
    gap: var(--s-4);
    margin-top: var(--s-4);
  }

  .error {
    margin-top: var(--s-3);
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }
</style>
