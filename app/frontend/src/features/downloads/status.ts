import { ConnectionStatus, DownloadStatus } from '@/gen/armadarr/v1/download_clients_pb'

type Tone = 'check' | 'fail' | 'idle' | 'info' | 'ok' | 'wait'

interface Presentation {
  label: string
  tone: Tone
}

const downloadStatuses = {
  [DownloadStatus.UNSPECIFIED]: { label: 'Unknown', tone: 'idle' },
  [DownloadStatus.QUEUED]: { label: 'Queued', tone: 'idle' },
  [DownloadStatus.DOWNLOADING]: { label: 'Downloading', tone: 'info' },
  [DownloadStatus.STALLED]: { label: 'Stalled', tone: 'wait' },
  [DownloadStatus.PAUSED]: { label: 'Paused', tone: 'idle' },
  [DownloadStatus.CHECKING]: { label: 'Checking', tone: 'check' },
  [DownloadStatus.COMPLETED]: { label: 'Completed', tone: 'ok' },
  [DownloadStatus.FAILED]: { label: 'Failed', tone: 'fail' },
  [DownloadStatus.UNKNOWN]: { label: 'Unknown', tone: 'idle' },
} satisfies Record<DownloadStatus, Presentation>

export const downloadStatus = (status: DownloadStatus) => downloadStatuses[status]

const connectionStatuses = {
  [ConnectionStatus.UNSPECIFIED]: { label: 'Connecting', tone: 'check' },
  [ConnectionStatus.CONNECTING]: { label: 'Connecting', tone: 'check' },
  [ConnectionStatus.CONNECTED]: { label: 'Connected', tone: 'ok' },
  [ConnectionStatus.UNREACHABLE]: { label: 'Unreachable', tone: 'wait' },
} satisfies Record<ConnectionStatus, Presentation>

export const connectionStatus = (status: ConnectionStatus) => connectionStatuses[status]
