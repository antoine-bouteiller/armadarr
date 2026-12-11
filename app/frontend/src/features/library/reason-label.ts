import { m } from '@/lib/paraglide/messages'

const reasonLabels = new Map([
  ['blocklisted', () => m.release_reason_blocklisted()],
  ['not_original_audio', () => m.release_reason_not_original_audio()],
  ['not_upgrade', () => m.release_reason_not_upgrade()],
  ['quality_not_allowed', () => m.release_reason_quality_not_allowed()],
  ['reserved', () => m.release_reason_reserved()],
  ['runtime_unknown', () => m.release_reason_runtime_unknown()],
  ['score_below_minimum', () => m.release_reason_score_below_minimum()],
  ['score_unknown', () => m.release_reason_score_unknown()],
  ['size_too_large', () => m.release_reason_size_too_large()],
  ['size_too_small', () => m.release_reason_size_too_small()],
  ['unaired', () => m.release_reason_unaired()],
  ['wrong_or_unmatched', () => m.release_reason_wrong_or_unmatched()],
])

/** Describes a backend reason; its "(episode N)" or "(file N)" suffix shows only as an episode code, never as a raw ID. */
export const reasonLabel = (reason: string, episodeCode: (episodeId: number) => string | undefined) => {
  const separator = reason.indexOf(' (')
  const code = separator === -1 ? reason : reason.slice(0, separator)
  const describe = reasonLabels.get(code)
  if (describe === undefined) {
    return code.replaceAll('_', ' ')
  }
  const description = describe()
  const episodeId = / \(episode (?<id>\d+)\)$/u.exec(reason)?.groups?.['id']
  const label = episodeId === undefined ? undefined : episodeCode(Number(episodeId))
  return label === undefined ? description : `${description} (${label})`
}
