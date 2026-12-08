<script lang="ts">
  import { create } from '@bufbuild/protobuf'
  import type { MessageInitShape } from '@bufbuild/protobuf'
  import { EmptySchema } from '@bufbuild/protobuf/wkt'
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'
  import { onDestroy, untrack } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import CheckRow from '@/components/ui/forms/check-row/check-row.svelte'
  import Combobox from '@/components/ui/forms/combobox/combobox.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import TextField from '@/components/ui/forms/text-field/text-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import { IndexerKind, IndexerSettingsSchema } from '@/gen/armadarr/v1/indexers_pb'
  import type {
    GetTorznabCategoriesRequest,
    GetTorznabCategoriesResponse,
    Indexer,
    IndexerService,
    TorznabCategory,
    TorznabSettingsSchema,
    UpdateIndexerRequest,
  } from '@/gen/armadarr/v1/indexers_pb'

  import { nyaaCategories, nyaaFilters, urlError } from './settings'

  interface Props {
    client: Client<typeof IndexerService>
    indexer?: Indexer
    onclose: () => void
    onchange: () => void
  }

  const { client, indexer, onchange, onclose }: Props = $props()
  const initial = untrack(() => indexer)
  const kind = initial?.kind ?? IndexerKind.TORZNAB
  const torznab = kind === IndexerKind.TORZNAB
  const ygg = kind === IndexerKind.YGG_REBORN
  const nyaa = kind === IndexerKind.NYAA
  const editableUrl = nyaa || kind === IndexerKind.EZTV || kind === IndexerKind.LIME_TORRENTS
  const settings = initial?.settings?.kind
  const savedFeed = settings?.case === 'torznab' ? settings.value : undefined
  const savedUrl = settings?.value?.url ?? ''
  const hasSecret = ygg ? initial?.hasPasskey : initial?.hasApiKey
  const tierHint = $props.id()

  let open = $state(true)
  let name = $state(initial?.name ?? '')
  let url = $state(savedUrl)
  let category = $state(settings?.case === 'nyaa' ? settings.value.category || '0_0' : '0_0')
  let filter = $state(settings?.case === 'nyaa' ? String(settings.value.filter) : '0')
  let movieCategories = $state([...(savedFeed?.movieCategories ?? [])])
  let seriesCategories = $state([...(savedFeed?.seriesCategories ?? [])])
  let useByparr = $state(savedFeed?.useByparr ?? false)
  let lastResort = $state(initial?.lastResort ?? false)
  let rss = $state((initial?.rss ?? true) && !initial?.lastResort)
  let secret = $state('')
  let clearSecret = $state(false)
  let saving = $state(false)
  let failure = $state<string>()
  let confirming = $state(false)
  let deleting = $state(false)
  let deleteFailed = $state(false)
  let categories = $state.raw<GetTorznabCategoriesResponse>()
  let loadingCategories = $state(false)
  let categoriesFailed = $state(false)
  let lookup: AbortController | undefined = undefined
  let mounted = true

  const trimmedUrl = $derived(url.trim())
  const invalidUrl = $derived(torznab || trimmedUrl !== '' ? urlError(trimmedUrl, torznab) : undefined)
  const changedUrl = $derived(trimmedUrl !== savedUrl)
  const valid = $derived(invalidUrl === undefined && (!torznab || name.trim() !== ''))

  const setTier = (next: boolean) => {
    lastResort = next
    if (next) {
      rss = false
    }
  }
  const invalidateLookup = () => {
    lookup?.abort()
    loadingCategories = false
    categoriesFailed = false
  }
  const changeUrl = (next: string) => {
    const previous = trimmedUrl
    url = next
    if (torznab && previous !== trimmedUrl) {
      invalidateLookup()
      categories = undefined
      movieCategories = changedUrl ? [] : [...(savedFeed?.movieCategories ?? [])]
      seriesCategories = changedUrl ? [] : [...(savedFeed?.seriesCategories ?? [])]
      if (!changedUrl && savedUrl) {
        void loadCategories()
      }
    }
  }
  const changeSecret = (next: string) => {
    invalidateLookup()
    secret = next
    if (next.trim()) {
      clearSecret = false
    }
  }
  const changeByparr = (next: boolean) => {
    invalidateLookup()
    useByparr = next
  }
  const changeClear = (next: boolean) => {
    invalidateLookup()
    clearSecret = next
    if (next) {
      secret = ''
    }
  }
  const toOptions = (available: TorznabCategory[] | undefined, selected: number[]) => [
    ...(available ?? []).map(({ id, label }) => ({ label, value: id })),
    ...selected
      .filter((id) => !available?.some((option) => option.id === id))
      .map((id) => ({
        label: `${available ? 'Unavailable' : 'Saved'} category (${id})`,
        value: id,
      })),
  ]

  const loadCategories = async () => {
    if (invalidUrl !== undefined) {
      return
    }
    invalidateLookup()
    lookup = new AbortController()
    const { signal } = lookup
    let credential: GetTorznabCategoriesRequest['credential'] | undefined = undefined
    if (secret.trim()) {
      credential = { case: 'apiKey', value: secret }
    } else if (!clearSecret && !changedUrl && initial?.hasApiKey) {
      credential = { case: 'savedIndexerId', value: initial.id }
    }
    loadingCategories = true
    try {
      const loaded = await client.getTorznabCategories({ credential, url: trimmedUrl, useByparr }, { signal })
      if (!signal.aborted && open) {
        categories = loaded
      }
    } catch {
      if (!signal.aborted && open) {
        categoriesFailed = true
      }
    } finally {
      if (!signal.aborted && open) {
        loadingCategories = false
      }
    }
  }

  $effect(() => {
    if (torznab && savedUrl) {
      untrack(() => void loadCategories())
    }
  })
  onDestroy(() => {
    mounted = false
    lookup?.abort()
  })
  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  const createSettings = (value: MessageInitShape<typeof IndexerSettingsSchema>['kind']) => create(IndexerSettingsSchema, { kind: value })

  const driverSettings = (feed: MessageInitShape<typeof TorznabSettingsSchema>) => {
    switch (kind) {
      case IndexerKind.TORZNAB: {
        return createSettings({ case: 'torznab', value: feed })
      }
      case IndexerKind.NYAA: {
        return createSettings({ case: 'nyaa', value: { category, filter: Number(filter), url: trimmedUrl } })
      }
      case IndexerKind.EZTV: {
        return createSettings({ case: 'eztv', value: { url: trimmedUrl } })
      }
      case IndexerKind.LIME_TORRENTS: {
        return createSettings({ case: 'limeTorrents', value: { url: trimmedUrl } })
      }
      default: {
        return undefined
      }
    }
  }

  const updateCredential = (replacement?: string): UpdateIndexerRequest['credentialChange'] | undefined => {
    if (torznab) {
      if (replacement) {
        return { case: 'apiKey', value: replacement }
      }
      // Keeping the stored key would send it to the new endpoint on the next call.
      if (clearSecret || changedUrl) {
        return { case: 'clearApiKey', value: create(EmptySchema) }
      }
    } else if (ygg) {
      if (replacement) {
        return { case: 'passkey', value: replacement }
      }
      if (clearSecret) {
        return { case: 'clearPasskey', value: create(EmptySchema) }
      }
    }
    return undefined
  }

  const save = async () => {
    if (!valid || saving) {
      return
    }
    saving = true
    failure = undefined
    const feed = { movieCategories: [...movieCategories], seriesCategories: [...seriesCategories], url: trimmedUrl, useByparr }
    const replacement = secret.trim() ? secret : undefined
    try {
      await (initial
        ? client.updateIndexer({
            credentialChange: updateCredential(replacement),
            id: initial.id,
            lastResort,
            name: torznab ? name.trim() : undefined,
            rss,
            settings: driverSettings(feed),
          })
        : client.createTorznabIndexer({ apiKey: replacement, lastResort, name: name.trim(), rss, settings: feed }))
      onchange()
      if (mounted && open) {
        open = false
      }
    } catch (error) {
      if (mounted && open) {
        failure = ConnectError.from(error).code === Code.AlreadyExists ? 'That name is already in use.' : 'Indexer settings could not be saved.'
      }
    } finally {
      if (mounted && open) {
        saving = false
      }
    }
  }

  const askRemove = () => {
    deleteFailed = false
    confirming = true
  }
  const remove = async () => {
    if (!initial || !torznab || deleting) {
      return
    }
    deleting = true
    deleteFailed = false
    try {
      await client.deleteTorznabIndexer({ id: initial.id })
      onchange()
      if (mounted && open) {
        confirming = false
        open = false
      }
    } catch {
      if (mounted && confirming) {
        deleteFailed = true
      }
    } finally {
      if (mounted) {
        deleting = false
      }
    }
  }
</script>

<Dialog bind:open title={initial ? `${initial.name} advanced settings` : 'Add Torznab indexer'}>
  <fieldset class="fields" disabled={saving}>
    {#if torznab}
      <TextField autocomplete="off" label="Name" bind:value={name} />
      <TextField
        {...{ type: 'url' }}
        autocomplete="off"
        error={trimmedUrl ? invalidUrl : undefined}
        label="Torznab feed URL"
        mono
        placeholder="http://localhost:9117/torznab/feed"
        spellcheck={false}
        bind:value={() => url, changeUrl}
      />
    {:else if editableUrl}
      <TextField
        {...{ type: 'url' }}
        autocomplete="off"
        error={invalidUrl}
        hint="Leave blank to use the built-in URL."
        label="Base URL override"
        mono
        spellcheck={false}
        bind:value={() => url, changeUrl}
      />
      {#if nyaa}
        <div class="two">
          <SelectField label="Category" options={nyaaCategories} bind:value={category} />
          <SelectField label="Filter" options={nyaaFilters} bind:value={filter} />
        </div>
      {/if}
    {/if}
    {#if ygg || torznab}
      <TextField
        {...{ type: 'password' }}
        autocomplete="new-password"
        label={ygg ? 'Passkey' : 'API key (optional)'}
        placeholder={hasSecret && !changedUrl ? 'Set · leave blank to keep it' : ''}
        bind:value={() => secret, changeSecret}
      />
      {#if hasSecret && !changedUrl}
        <CheckRow
          title={ygg ? 'Remove saved passkey' : 'Remove saved API key'}
          description={ygg ? 'This also turns off YggReborn.' : undefined}
          bind:checked={() => clearSecret, changeClear}
        />
      {/if}
    {/if}
    {#if ygg}
      <p class="hint">A saved passkey is required to enable or test YggReborn.</p>
    {:else if torznab}
      {#if hasSecret && changedUrl}<p class="hint">Saving a new URL removes the saved API key unless you enter a replacement.</p>{/if}
      <CheckRow
        title="Solve challenges with Byparr"
        description="When the feed answers with a Cloudflare challenge, Byparr receives the feed URL with its API key."
        bind:checked={() => useByparr, changeByparr}
      />
      <div class="actions">
        <Button disabled={invalidUrl !== undefined || loadingCategories} onclick={loadCategories} size="sm">Load categories</Button>
        <p class:failure={categoriesFailed} class="hint" role="status">
          {loadingCategories ? 'Loading categories…' : categoriesFailed ? 'Categories could not be loaded.' : ''}
        </p>
      </div>
      <div class="two">
        <Combobox
          disabled={!categories}
          emptyLabel="All categories"
          label="Movie categories"
          options={toOptions(categories?.movies, movieCategories)}
          bind:value={movieCategories}
        />
        <Combobox
          disabled={!categories}
          emptyLabel="All categories"
          label="Series categories"
          options={toOptions(categories?.series, seriesCategories)}
          bind:value={seriesCategories}
        />
      </div>
    {/if}
    <div class="two">
      <label class="check"><input aria-describedby={tierHint} bind:checked={() => lastResort, setTier} type="checkbox" /> Last resort</label>
      <label class="check"><input aria-describedby={tierHint} bind:checked={rss} disabled={lastResort} type="checkbox" /> RSS</label>
    </div>
    <p class="hint" id={tierHint}>Last-resort indexers run only after regular automatic search finds no acceptable release. They can’t use RSS.</p>
  </fieldset>
  {#if failure}<p class="failure" role="alert">{failure}</p>{/if}
  {#snippet footer()}
    {#if torznab && initial}
      <span class="start"><Button disabled={saving || deleting} onclick={askRemove} variant="ghost">Remove</Button></span>
    {/if}
    <Button onclick={() => (open = false)} variant="ghost">Cancel</Button>
    <Button disabled={!valid || saving || deleting} onclick={save} variant="primary">{initial ? 'Save' : 'Add indexer'}</Button>
  {/snippet}
</Dialog>

{#if torznab && initial}
  <Dialog bind:open={confirming} closeButton={false} title="Remove Torznab indexer?">
    <p class="hint">This deletes its settings and statistics. Existing downloads are not affected.</p>
    {#if deleteFailed}<p class="failure" role="alert">The indexer could not be removed.</p>{/if}
    {#snippet footer()}
      <Button onclick={() => (confirming = false)} variant="ghost">Cancel</Button>
      <Button disabled={deleting} onclick={remove} variant="danger">Remove</Button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .fields {
    display: grid;
    min-width: 0;
    gap: var(--s-3);
    margin: 0;
    padding: 0;
    border: 0;
  }

  .two {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--s-3);
  }

  .start {
    margin-right: auto;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2);
  }

  .check {
    display: flex;
    align-items: center;
    gap: var(--s-2);
    padding: var(--s-3);
    border-radius: var(--r-btn);
    background: var(--surface-2);
  }

  .check input {
    width: 16px;
    height: 16px;
    margin: 0;
    accent-color: var(--accent);
  }

  .check:has(:disabled) {
    opacity: 0.6;
  }

  .hint,
  .failure {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .failure {
    color: var(--fail);
  }
</style>
