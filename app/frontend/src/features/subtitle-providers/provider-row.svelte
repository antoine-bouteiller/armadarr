<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import { formatCount, formatDuration } from '@/features/sources/format'
  import SourceRow from '@/features/sources/source-row.svelte'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import { SubtitleProviderFailure, SubtitleProviderKind } from '@/gen/armadarr/v1/subtitle_providers_pb'
  import type { SubtitleProvider, SubtitleProvidersService, SubtitleProviderStats } from '@/gen/armadarr/v1/subtitle_providers_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    client: Client<typeof SubtitleProvidersService>
    id: string
    issue?: Issue
    onadvanced: () => void
    ontested: () => void
    onupdate: (provider: SubtitleProvider) => void
    provider: SubtitleProvider
    stats?: SubtitleProviderStats
  }

  const { client, id, issue, onadvanced, ontested, onupdate, provider, stats }: Props = $props()
  const canConfigure = $derived(provider.kind === SubtitleProviderKind.OPEN_SUBTITLES_COM)
  const facts = $derived<[string, string][]>([
    [m.subtitle_providers_stat_searches(), formatCount(stats?.searches)],
    [m.subtitle_providers_stat_downloads(), formatCount(stats?.downloads)],
    [m.sources_stat_failures(), formatCount(stats?.failures)],
    [m.sources_stat_response(), formatDuration(stats?.meanResponse)],
  ])
  const failures = new Map([
    [SubtitleProviderFailure.BLOCKED, m.subtitle_providers_failure_blocked],
    [SubtitleProviderFailure.INVALID_RESPONSE, m.sources_failure_invalid_response],
    [SubtitleProviderFailure.QUOTA_EXCEEDED, m.subtitle_providers_failure_quota],
    [SubtitleProviderFailure.RATE_LIMITED, m.sources_failure_rate_limited],
    [SubtitleProviderFailure.UNAUTHORIZED, m.sources_failure_unauthorized],
    [SubtitleProviderFailure.UNREACHABLE, m.sources_failure_unreachable],
  ])

  const toggle = async (enabled: boolean) => {
    const { provider: updated } = await client.updateSubtitleProvider({ enabled, id: provider.id })
    if (updated) {
      onupdate(updated)
    }
  }

  const test = async () => {
    const { elapsed, failure } = await client.testSubtitleProvider({ id: provider.id })
    ontested()
    return {
      elapsed,
      failure: failure === SubtitleProviderFailure.UNSPECIFIED ? undefined : (failures.get(failure)?.() ?? m.sources_test_failed()),
    }
  }
</script>

<SourceRow
  backoffUntil={provider.backoffUntil}
  enabled={provider.enabled}
  errorMessage={connectMessage}
  {facts}
  here="/settings/subtitles"
  {id}
  {issue}
  name={provider.name}
  onadvanced={canConfigure ? onadvanced : undefined}
  ontest={test}
  ontoggle={toggle}
  prerequisite={canConfigure && !provider.hasCredentials ? m.subtitle_providers_credentials_required() : undefined}
  quotaUntil={provider.quotaUntil}
/>
