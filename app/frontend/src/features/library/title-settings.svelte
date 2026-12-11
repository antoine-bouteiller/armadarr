<script lang="ts">
  import type { Snippet } from 'svelte'

  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { QualityProfileSummary } from '@/gen/armadarr/v1/profiles_pb'
  import { m } from '@/lib/paraglide/messages'
  import { getLocale } from '@/lib/paraglide/runtime'

  import { languageName } from './media-format'
  import { originalLanguageCodes } from './original-languages'

  interface Props {
    /** The field that differs by kind: minimum availability or series type. */
    extra: Snippet
    folder: string
    /** The operator's original language, or empty to follow TMDB. */
    languageOverride: string
    /** Called after the operator changed a field. */
    onchange: () => void
    /** The stored profile id. It stays selectable when the list lacks it. */
    profile: string
    profiles: readonly QualityProfileSummary[]
    /** Why the profiles could not be listed. */
    profilesFailure?: string
    /** Identifiers at the metadata providers. */
    providers: readonly { href?: string; label: string; value: number }[]
    tmdbLanguage: string
  }

  let {
    extra,
    folder,
    languageOverride = $bindable(),
    onchange,
    profile = $bindable(),
    profiles,
    profilesFailure,
    providers,
    tmdbLanguage,
  }: Props = $props()

  const options = $derived([
    ...profiles.map((candidate) => ({ label: candidate.name, value: String(candidate.id) })),
    ...(profiles.some((candidate) => String(candidate.id) === profile) ? [] : [{ label: m.library_profile_fallback({ profile }), value: profile }]),
  ])

  const languageOptions = originalLanguageCodes
    .map((code) => ({ label: languageName(code), value: code }))
    .toSorted((left, right) => left.label.localeCompare(right.label, getLocale()))
</script>

<Panel title={m.library_settings()}>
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
  <dl class="kv">
    <dt>{m.library_folder()}</dt>
    <dd class="mono">{folder}</dd>
    {#each providers as provider (provider.label)}
      <dt>{provider.label}</dt>
      <dd>
        {#if provider.href !== undefined}
          <a href={provider.href} rel="noreferrer" target="_blank">{provider.value}</a>
        {:else}
          {provider.value}
        {/if}
      </dd>
    {/each}
  </dl>
</Panel>

<style>
  .fields {
    display: grid;
    gap: var(--s-4);
    padding: var(--s-4) var(--s-5) var(--s-5);
  }

  .error {
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  .kv {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: var(--s-2) var(--s-5);
    padding: var(--s-4) var(--s-5);
    border-top: 1px solid var(--line);
  }

  dt {
    padding-top: 2px;
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  dd {
    font: var(--t-subhead);
    overflow-wrap: anywhere;
  }

  .mono {
    font: var(--t-footnote);
    font-family: var(--font-mono);
  }

  a {
    color: var(--accent-text);
    font-weight: 600;
  }

  a:hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }
</style>
