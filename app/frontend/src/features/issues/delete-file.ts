import type { Issue } from '@/gen/armadarr/v1/issues_pb'

// Keep in sync with isScanVideo in app/backend/internal/core/library/scan_fs.go.
const video = /\.(?:mkv|mp4|m4v|avi|mov|ts|wmv|webm)$/i

/** Whether Delete file applies: a file the library scan does not account for, or an episode video it could not attach. A movie folder holding several videos is not a file. */
export const isDeletableFile = (issue: Pick<Issue, 'reason' | 'source' | 'subject'>) =>
  issue.source === 'library.scan' && (issue.reason === 'unexpected_file' || (issue.reason === 'ambiguous' && video.test(issue.subject)))
