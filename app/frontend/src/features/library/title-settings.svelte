<script lang="ts">
  import type { Snippet } from 'svelte'

  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { QualityProfileSummary } from '@/gen/armadarr/v1/profiles_pb'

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
    ...(profiles.some((candidate) => String(candidate.id) === profile) ? [] : [{ label: `Profile ${profile}`, value: profile }]),
  ])

  const languageOptions = originalLanguageCodes
    .map((code) => ({ label: languageName(code), value: code }))
    .toSorted((left, right) => left.label.localeCompare(right.label))
</script>

<Panel title="Settings">
  <form class="fields" {onchange} onsubmit={(event) => event.preventDefault()}>
    <SelectField label="Quality profile" {options} bind:value={profile} />
    {@render extra()}
    <SelectField
      label="Original language"
      options={[{ label: `As on TMDB (${languageName(tmdbLanguage)})`, value: '' }, ...languageOptions]}
      bind:value={languageOverride}
    />
    {#if profilesFailure !== undefined}<p class="error" role="alert">Profiles could not be listed: {profilesFailure}</p>{/if}
  </form>
  <dl class="kv">
    <dt>Folder</dt>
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
