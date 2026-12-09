const reasonLabels = new Map([
  ['blocklisted', 'This release is blocklisted.'],
  ['not_original_audio', 'Original audio is not listed.'],
  ['not_upgrade', 'This release does not upgrade an existing file.'],
  ['quality_not_allowed', 'This quality is not allowed by the profile.'],
  ['reserved', 'A download already covers some of this media.'],
  ['runtime_unknown', 'The runtime is unknown.'],
  ['score_below_minimum', 'The score is below the profile minimum.'],
  ['score_unknown', 'The score could not be fully evaluated.'],
  ['size_too_large', 'The release exceeds the profile size limit.'],
  ['size_too_small', 'The release is below the profile size limit.'],
  ['unaired', 'Not all covered episodes have aired.'],
  ['wrong_or_unmatched', 'This release does not match the search target.'],
])

/** Describes a backend reason; its "(episode N)" or "(file N)" suffix shows only as an episode code, never as a raw ID. */
export const reasonLabel = (reason: string, episodeCode: (episodeId: number) => string | undefined) => {
  const separator = reason.indexOf(' (')
  const code = separator === -1 ? reason : reason.slice(0, separator)
  const description = reasonLabels.get(code)
  if (description === undefined) {
    return code.replaceAll('_', ' ')
  }
  const episodeId = / \(episode (?<id>\d+)\)$/u.exec(reason)?.groups?.['id']
  const label = episodeId === undefined ? undefined : episodeCode(Number(episodeId))
  return label === undefined ? description : `${description} (${label})`
}
