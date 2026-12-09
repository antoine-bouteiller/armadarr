import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'

import { DownloadActivityService } from '@/gen/armadarr/v1/download_activity_pb'
import type { Issue } from '@/gen/armadarr/v1/issues_pb'

export const downloadActivityClient = createClient(DownloadActivityService, createConnectTransport({ baseUrl: '/api' }))

export interface DownloadIssue {
  clientId: number
  issueId: number
  itemId: string
  kind: 'ambiguous_download' | 'pending_removal'
  message: string
}

export const downloadIssue = ({
  id,
  message,
  reason,
  scope,
  source,
  subject,
}: Pick<Issue, 'id' | 'message' | 'reason' | 'scope' | 'source' | 'subject'>): DownloadIssue | undefined => {
  if (
    source !== 'downloads.activity' ||
    (reason !== 'ambiguous_download' && reason !== 'pending_removal') ||
    !/^[1-9]\d*$/.test(scope) ||
    !subject ||
    id <= 0
  ) {
    return undefined
  }
  const clientId = Number(scope)
  return clientId <= 2_147_483_647 ? { clientId, issueId: id, itemId: subject, kind: reason, message } : undefined
}
