import type { Issue } from '@/gen/armadarr/v1/issues_pb'

type DecisionIssue = Pick<Issue, 'id' | 'params' | 'reason' | 'scope' | 'source' | 'subject'>

export interface DownloadIssue {
  clientId: number
  issueId: number
  itemId: string
  kind: 'ambiguous_download' | 'pending_removal'
  issue: DecisionIssue
}

export const isPendingRemoval = (reason: string) => reason === 'pending_removal' || reason === 'pending_removal_with_episodes'

export const downloadIssue = (issue: DecisionIssue): DownloadIssue | undefined => {
  const { id, reason, scope, source, subject } = issue
  if (
    source !== 'downloads.activity' ||
    (reason !== 'ambiguous_download' && !isPendingRemoval(reason)) ||
    !/^[1-9]\d*$/.test(scope) ||
    !subject ||
    id <= 0
  ) {
    return undefined
  }
  const clientId = Number(scope)
  return clientId <= 2_147_483_647
    ? { clientId, issue, issueId: id, itemId: subject, kind: reason === 'ambiguous_download' ? reason : 'pending_removal' }
    : undefined
}
