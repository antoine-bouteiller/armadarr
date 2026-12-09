import type { GrabOffer } from '@/gen/armadarr/v1/grabbing_pb'

export const groupReleases = (offers: readonly GrabOffer[], hideInvalidQuality: boolean) => {
  const ready: GrabOffer[] = []
  const rejected: GrabOffer[] = []
  const wrong: GrabOffer[] = []
  let hidden = 0
  for (const offer of offers) {
    if (hideInvalidQuality && !offer.qualityAllowed) {
      hidden += 1
    } else if (!offer.matchesTarget) {
      wrong.push(offer)
    } else if (offer.reasons.length > 0) {
      rejected.push(offer)
    } else {
      ready.push(offer)
    }
  }
  const groups = [
    { key: 'ready', label: 'Ready to grab', rows: ready },
    { key: 'rejected', label: 'Matched but rejected', rows: rejected },
    { key: 'wrong', label: 'Wrong or unmatched', rows: wrong },
  ]
  for (const { rows } of groups) {
    rows.sort(({ score: first }, { score: second }) => {
      if (first === second) {
        return 0
      }
      if (first === undefined) {
        return 1
      }
      if (second === undefined) {
        return -1
      }
      return first > second ? -1 : 1
    })
  }
  return { groups, hidden }
}
