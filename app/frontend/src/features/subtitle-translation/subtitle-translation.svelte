<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import SourcePanel from '@/features/sources/source-panel.svelte'
  import type { IssueService } from '@/gen/armadarr/v1/issues_pb'
  import { TranslationProviderKind } from '@/gen/armadarr/v1/subtitle_translation_pb'
  import type { SubtitleTranslationService, TranslationProvider } from '@/gen/armadarr/v1/subtitle_translation_pb'
  import { m } from '@/lib/paraglide/messages'

  import TranslationDialog from './translation-dialog.svelte'
  import TranslationRow from './translation-row.svelte'

  interface Props {
    client: Client<typeof SubtitleTranslationService>
    issues?: Client<typeof IssueService>
    target?: string
  }

  const { client, issues, target }: Props = $props()
  let editing = $state.raw<TranslationProvider>()

  // Issue scopes and focus links name the provider, so they cannot match a subtitle provider ID.
  const names = new Map<TranslationProviderKind, string>([
    [TranslationProviderKind.GEMINI, 'gemini'],
    [TranslationProviderKind.GOOGLE_TRANSLATE, 'google_translate'],
  ])
  const targetId = $derived([...names].find(([, name]) => name === target)?.[0].toString())
  const identify = (provider: TranslationProvider) => ({ ...provider, id: provider.kind })

  const loadItems = async (signal: AbortSignal) => {
    const { providers } = await client.listTranslationProviders({}, { signal })
    return providers.map(identify)
  }
  const loadStats = async (days: number, signal: AbortSignal) => {
    const { stats } = await client.getTranslationProviderStats({ days }, { signal })
    return new Map<number, (typeof stats)[number]>(stats.map((stat) => [stat.kind, stat]))
  }
</script>

<SourcePanel
  description={m.subtitle_translation_description()}
  issueScope={(id) => `provider/${names.get(id)}`}
  issueSource="subtitles.translation"
  {issues}
  listError={m.subtitle_translation_load_failed()}
  listRetry={m.subtitle_translation_retry_list()}
  {loadItems}
  {loadStats}
  statsError={m.subtitle_translation_stats_failed()}
  target={targetId}
  title={m.subtitle_translation_title()}
>
  {#snippet row(provider, stats, issue, id, update, refresh)}
    <TranslationRow
      {client}
      {id}
      {issue}
      onadvanced={() => (editing = provider)}
      ontested={refresh}
      onupdate={(updated) => update(identify(updated))}
      {provider}
      {stats}
    />
  {/snippet}
  {#snippet footer(refresh)}
    {#if editing}
      <TranslationDialog {client} onchange={refresh} onclose={() => (editing = undefined)} provider={editing} />
    {/if}
  {/snippet}
</SourcePanel>
