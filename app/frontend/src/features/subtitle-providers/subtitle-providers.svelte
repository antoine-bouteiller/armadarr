<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import SourcePanel from '@/features/sources/source-panel.svelte'
  import type { IssueService } from '@/gen/armadarr/v1/issues_pb'
  import type { SubtitleProvider, SubtitleProvidersService } from '@/gen/armadarr/v1/subtitle_providers_pb'
  import { m } from '@/lib/paraglide/messages'

  import ProviderDialog from './provider-dialog.svelte'
  import ProviderRow from './provider-row.svelte'

  interface Props {
    client: Client<typeof SubtitleProvidersService>
    issues?: Client<typeof IssueService>
    target?: string
  }

  const { client, issues, target }: Props = $props()
  let editing = $state.raw<SubtitleProvider>()

  const loadItems = async (signal: AbortSignal) => {
    const { providers } = await client.listSubtitleProviders({}, { signal })
    return providers
  }
  const loadStats = async (days: number, signal: AbortSignal) => {
    const { stats } = await client.getSubtitleProviderStats({ days }, { signal })
    return new Map(stats.map((stat) => [stat.providerId, stat]))
  }
</script>

<SourcePanel
  description={m.subtitle_providers_description()}
  issueScope={(id) => `provider/${id}`}
  issueSource="subtitles.providers"
  {issues}
  listError={m.subtitle_providers_load_failed()}
  listRetry={m.subtitle_providers_retry_list()}
  {loadItems}
  {loadStats}
  statsError={m.subtitle_providers_stats_failed()}
  {target}
  title={m.subtitle_providers_title()}
>
  {#snippet row(provider, stats, issue, id, update, refresh)}
    <ProviderRow {client} {id} {issue} onadvanced={() => (editing = provider)} ontested={refresh} onupdate={update} {provider} {stats} />
  {/snippet}
  {#snippet footer(refresh)}
    {#if editing}
      <ProviderDialog {client} onchange={refresh} onclose={() => (editing = undefined)} provider={editing} />
    {/if}
  {/snippet}
</SourcePanel>
