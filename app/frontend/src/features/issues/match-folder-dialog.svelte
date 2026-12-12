<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryService, LibrarySettingsService, TitleSearchResult } from '@/gen/armadarr/v1/library_pb'
  import { ProfileMediaKind } from '@/gen/armadarr/v1/profiles_pb'
  import type { ProfileService, QualityProfileSummary } from '@/gen/armadarr/v1/profiles_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import { folderNameOf, rootIdOfScope, titleSearchOf } from './match-folder'

  interface Props {
    issue: Issue
    library: Client<typeof LibraryService>
    onclose: () => void
    /** Called once the folder was matched. */
    onmatched: () => void
    profiles: Client<typeof ProfileService>
    settings: Client<typeof LibrarySettingsService>
  }

  const { issue, library, onclose, onmatched, profiles, settings }: Props = $props()

  const searchDelayMs = 300

  let open = $state(true)
  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const folderName = $derived(folderNameOf(issue.subject))

  let mediaKind = $state<LibraryMediaKind>()
  let choices = $state.raw<readonly QualityProfileSummary[]>([])
  let profile = $state('')
  let query = $state('')
  let year = $state('')
  let results = $state.raw<readonly TitleSearchResult[]>()
  let picked = $state<number>()
  let setupFailure = $state<string>()
  let searchFailure = $state<string>()
  let matchFailure = $state<string>()
  let matching = $state(false)
  let searching = $state(false)

  const yearInvalid = $derived(year.trim() !== '' && !/^\d{4}$/.test(year.trim()))

  let latest = 0
  let timer: ReturnType<typeof setTimeout> | undefined = undefined
  const search = async (kind: LibraryMediaKind, preselect: boolean) => {
    latest += 1
    const mine = latest
    const text = query.trim()
    if (text === '' || yearInvalid) {
      results = []
      picked = undefined
      searchFailure = undefined
      searching = false
      return
    }
    searching = true
    try {
      const response = await library.searchTitles({ mediaKind: kind, query: text, year: year.trim() === '' ? 0 : Number(year) })
      if (mine === latest) {
        results = response.titles
        searchFailure = undefined
        // A new search keeps the operator's pick while it is listed, and never replaces it with another title.
        picked = preselect ? response.titles[0]?.tmdbId : response.titles.find((title) => title.tmdbId === picked)?.tmdbId
      }
    } catch (error) {
      if (mine === latest) {
        results = []
        picked = undefined
        searchFailure = connectMessage(error)
      }
    } finally {
      if (mine === latest) {
        searching = false
      }
    }
  }

  const searchSoon = () => {
    clearTimeout(timer)
    if (mediaKind !== undefined) {
      latest += 1
      searching = true
      const kind = mediaKind
      timer = setTimeout(() => void search(kind, false), searchDelayMs)
    }
  }

  const setup = async () => {
    try {
      // The folder's name, without its id tokens, is the first search.
      const { query: firstQuery, year: firstYear } = titleSearchOf(folderName)
      query = firstQuery
      year = firstYear === 0 ? '' : String(firstYear)
      const rootId = rootIdOfScope(issue.scope)
      const [{ rootFolders }, { defaults }] = await Promise.all([settings.listRootFolders({}), settings.getAddDefaults({})])
      const root = rootFolders.find((candidate) => candidate.id === rootId)
      if (root === undefined) {
        setupFailure = m.issues_match_root_missing()
        return
      }
      const { mediaKind: kind } = root
      const isMovie = kind === LibraryMediaKind.MOVIE
      const [listed] = await Promise.all([
        profiles.listQualityProfiles({ mediaKind: isMovie ? ProfileMediaKind.MOVIE : ProfileMediaKind.SERIES }),
        search(kind, true),
      ])
      choices = listed.profiles.toSorted((first, second) => first.name.localeCompare(second.name))
      const preferred = (isMovie ? defaults?.movie : defaults?.series)?.qualityProfileId
      profile = String((choices.find((choice) => choice.id === preferred) ?? choices[0])?.id ?? '')
      mediaKind = kind
    } catch (error) {
      setupFailure = connectMessage(error)
    }
  }

  $effect(() => {
    void setup()
    return () => clearTimeout(timer)
  })

  const confirm = async () => {
    const rootFolderId = rootIdOfScope(issue.scope)
    if (rootFolderId === undefined || picked === undefined || !ready) {
      return
    }
    const title = results?.find((candidate) => candidate.tmdbId === picked)
    matching = true
    matchFailure = undefined
    try {
      await library.matchFolder({ folderName, qualityProfileId: Number(profile), rootFolderId, tmdbId: picked })
      showToast(m.issues_match_done({ title: title?.title ?? folderName }))
      onmatched()
      open = false
    } catch (error) {
      matchFailure = connectMessage(error)
    } finally {
      matching = false
    }
  }

  const ready = $derived(mediaKind !== undefined && picked !== undefined && profile !== '' && !matching && !searching && !yearInvalid)
</script>

<Dialog bind:open title={m.issues_match_folder()}>
  <p class="folder">{issue.subject}</p>
  {#if setupFailure !== undefined}
    <p class="failure" role="alert">{setupFailure}</p>
  {:else if mediaKind === undefined}
    <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else}
    <div class="search">
      <TextField autocomplete="off" label={m.issues_match_title()} oninput={searchSoon} bind:value={query} />
      <TextField
        autocomplete="off"
        error={yearInvalid ? m.issues_match_year_invalid() : undefined}
        label={m.issues_match_year()}
        oninput={searchSoon}
        placeholder={m.issues_match_year_placeholder()}
        bind:value={year}
      />
    </div>
    {#if searchFailure !== undefined}
      <p class="failure" role="alert">{searchFailure}</p>
    {:else if results !== undefined && results.length === 0}
      <p class="note">{m.issues_match_no_result()}</p>
    {:else if results !== undefined}
      <div aria-label={m.issues_match_results()} class="results" role="radiogroup">
        {#each results as title (title.tmdbId)}
          <label class="result">
            <input checked={picked === title.tmdbId} name="title" onchange={() => (picked = title.tmdbId)} type="radio" value={title.tmdbId} />
            <span>
              <b>{title.title}{title.year > 0 ? ` (${title.year})` : ''}</b>
              <span class="detail">{title.libraryId > 0 ? m.issues_match_in_library() : `TMDB ${title.tmdbId}`}</span>
            </span>
          </label>
        {/each}
      </div>
    {/if}
    <SelectField
      label={m.issues_match_profile()}
      options={choices.map((choice) => ({ label: choice.name, value: String(choice.id) }))}
      bind:value={profile}
    />
    {#if choices.length === 0}<p class="note">{m.issues_match_no_profile()}</p>{/if}
  {/if}
  {#if matchFailure !== undefined}<p class="failure" role="alert">{matchFailure}</p>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={!ready} onclick={confirm} variant="primary">{m.issues_match_use()}</Button>
  {/snippet}
</Dialog>

<style>
  .folder {
    color: var(--text-muted);
    font: var(--t-footnote);
    font-family: var(--font-mono);
    overflow-wrap: anywhere;
  }

  .loading {
    display: grid;
    gap: var(--s-3);
  }

  .search {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 96px;
    gap: var(--s-3);
  }

  .results {
    display: grid;
    gap: var(--s-1);
    max-height: 248px;
    overflow-y: auto;
  }

  .result {
    display: flex;
    gap: var(--s-3);
    align-items: flex-start;
    padding: var(--s-3);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    cursor: pointer;
  }

  .result:has(:checked) {
    background: var(--accent-soft);
  }

  .result input {
    margin-top: 3px;
    accent-color: var(--accent);
  }

  b {
    display: block;
    font: var(--t-subhead);
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .detail,
  .note {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .failure {
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  @media (max-width: 640px) {
    .search {
      grid-template-columns: 1fr;
    }
  }
</style>
