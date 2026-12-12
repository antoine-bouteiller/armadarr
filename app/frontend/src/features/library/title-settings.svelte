<script lang="ts">
  import type { Snippet } from 'svelte'

  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type { QualityProfileSummary } from '@/gen/armadarr/v1/profiles_pb'
  import { m } from '@/lib/paraglide/messages'
  import { getLocale } from '@/lib/paraglide/runtime'

  import { languageName } from './media-format'
  import { originalLanguageCodes } from './original-languages'

  interface Props {
    /** The field that differs by kind: minimum availability or series type. */
    extra: Snippet
    /** The operator's original language, or empty to follow TMDB. */
    languageOverride: string
    /** Called after the operator changed a field. */
    onchange: () => void
    onclose: () => void
    /** The stored profile id. It stays selectable when the list lacks it. */
    profile: string
    profiles: readonly QualityProfileSummary[]
    /** Why the profiles could not be listed. */
    profilesFailure?: string
    tmdbLanguage: string
  }

  let { extra, languageOverride = $bindable(), onchange, onclose, profile = $bindable(), profiles, profilesFailure, tmdbLanguage }: Props = $props()

  let open = $state(true)

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const options = $derived([
    ...profiles.map((candidate) => ({ label: candidate.name, value: String(candidate.id) })),
    ...(profiles.some((candidate) => String(candidate.id) === profile) ? [] : [{ label: m.library_profile_fallback({ profile }), value: profile }]),
  ])

  const languageOptions = originalLanguageCodes
    .map((code) => ({ label: languageName(code), value: code }))
    .toSorted((left, right) => left.label.localeCompare(right.label, getLocale()))
</script>

<Dialog bind:open title={m.library_settings()}>
  <form class="fields" {onchange} onsubmit={(event) => event.preventDefault()}>
    <SelectField label={m.library_quality_profile()} {options} bind:value={profile} />
    {@render extra()}
    <SelectField
      label={m.library_original_language()}
      options={[{ label: m.library_original_language_tmdb({ language: languageName(tmdbLanguage) }), value: '' }, ...languageOptions]}
      bind:value={languageOverride}
    />
    {#if profilesFailure !== undefined}<p class="error" role="alert">{m.library_profiles_failed({ error: profilesFailure })}</p>{/if}
  </form>
</Dialog>

<style>
  .fields {
    display: grid;
    gap: var(--s-4);
  }

  .error {
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }
</style>
