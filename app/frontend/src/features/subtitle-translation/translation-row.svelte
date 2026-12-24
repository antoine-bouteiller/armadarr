<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import { formatCount, formatDuration } from '@/features/sources/format'
  import SourceRow from '@/features/sources/source-row.svelte'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import { TranslationProviderFailure, TranslationProviderKind } from '@/gen/armadarr/v1/subtitle_translation_pb'
  import type { SubtitleTranslationService, TranslationProvider, TranslationProviderStats } from '@/gen/armadarr/v1/subtitle_translation_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    client: Client<typeof SubtitleTranslationService>
    id: string
    issue?: Issue
    onadvanced: () => void
    ontested: () => void
    onupdate: (provider: TranslationProvider) => void
    provider: TranslationProvider
    stats?: TranslationProviderStats
  }

  const { client, id, issue, onadvanced, ontested, onupdate, provider, stats }: Props = $props()
  const canConfigure = $derived(provider.kind === TranslationProviderKind.GEMINI)
  const facts = $derived<[string, string][]>([
    [m.subtitle_translation_stat_translations(), formatCount(stats?.translations)],
    [m.sources_stat_failures(), formatCount(stats?.failures)],
    [m.sources_stat_response(), formatDuration(stats?.meanResponse)],
  ])
  const failures = new Map([
    [TranslationProviderFailure.BLOCKED, m.subtitle_providers_failure_blocked],
    [TranslationProviderFailure.INVALID_RESPONSE, m.sources_failure_invalid_response],
    [TranslationProviderFailure.RATE_LIMITED, m.sources_failure_rate_limited],
    [TranslationProviderFailure.UNAUTHORIZED, m.sources_failure_unauthorized],
    [TranslationProviderFailure.UNREACHABLE, m.sources_failure_unreachable],
  ])

  const toggle = async (enabled: boolean) => {
    const { provider: updated } = await client.updateTranslationProvider({ enabled, kind: provider.kind })
    if (updated) {
      onupdate(updated)
    }
  }

  const test = async () => {
    const { elapsed, failure } = await client.testTranslationProvider({ kind: provider.kind })
    ontested()
    return {
      elapsed,
      failure: failure === TranslationProviderFailure.UNSPECIFIED ? undefined : (failures.get(failure)?.() ?? m.sources_test_failed()),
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
  prerequisite={canConfigure && !(provider.hasApiKey && provider.model) ? m.subtitle_translation_required() : undefined}
/>
