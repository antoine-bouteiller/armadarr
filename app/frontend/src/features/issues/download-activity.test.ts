import { expect, test } from 'vite-plus/test'

import { downloadIssue } from './download-activity'

test('routes download decisions to the listed issue instance and its exact client and item', () => {
  const issue = {
    id: 123,
    message: 'No unique match',
    reason: 'ambiguous_download',
    scope: '429',
    source: 'downloads.activity',
    subject: 'Client:Opaque-Hash',
  }
  expect(downloadIssue(issue)).toEqual({
    clientId: 429,
    issueId: 123,
    itemId: 'Client:Opaque-Hash',
    kind: 'ambiguous_download',
    message: 'No unique match',
  })
  expect(downloadIssue({ ...issue, id: 0 })).toBeUndefined()
  expect(downloadIssue({ ...issue, reason: 'pending_removal' })?.kind).toBe('pending_removal')
  expect(downloadIssue({ ...issue, source: 'downloads.poller' })).toBeUndefined()
  expect(downloadIssue({ ...issue, scope: '429,430' })).toBeUndefined()
  expect(downloadIssue({ ...issue, scope: '2147483648' })).toBeUndefined()
  expect(downloadIssue({ ...issue, reason: 'unreachable' })).toBeUndefined()
})
