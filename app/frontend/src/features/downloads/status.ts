import { ConnectionStatus, DownloadStatus } from '@/gen/armadarr/v1/download_clients_pb'
import { m } from '@/lib/paraglide/messages'

type Tone = 'check' | 'fail' | 'idle' | 'info' | 'ok' | 'wait'

interface Presentation {
  label: string
  tone: Tone
}

const downloadStatuses = {
  [DownloadStatus.UNSPECIFIED]: () => ({ label: m.downloads_status_unknown(), tone: 'idle' }),
  [DownloadStatus.QUEUED]: () => ({ label: m.downloads_status_queued(), tone: 'idle' }),
  [DownloadStatus.DOWNLOADING]: () => ({ label: m.downloads_status_downloading(), tone: 'info' }),
  [DownloadStatus.STALLED]: () => ({ label: m.downloads_status_stalled(), tone: 'wait' }),
  [DownloadStatus.PAUSED]: () => ({ label: m.downloads_status_paused(), tone: 'idle' }),
  [DownloadStatus.CHECKING]: () => ({ label: m.downloads_status_checking(), tone: 'check' }),
  [DownloadStatus.COMPLETED]: () => ({ label: m.downloads_status_completed(), tone: 'ok' }),
  [DownloadStatus.FAILED]: () => ({ label: m.downloads_status_failed(), tone: 'fail' }),
  [DownloadStatus.UNKNOWN]: () => ({ label: m.downloads_status_unknown(), tone: 'idle' }),
} satisfies Record<DownloadStatus, () => Presentation>

export const downloadStatus = (status: DownloadStatus): Presentation => downloadStatuses[status]()

const connectionStatuses = {
  [ConnectionStatus.UNSPECIFIED]: () => ({ label: m.downloads_connection_connecting(), tone: 'check' }),
  [ConnectionStatus.CONNECTING]: () => ({ label: m.downloads_connection_connecting(), tone: 'check' }),
  [ConnectionStatus.CONNECTED]: () => ({ label: m.downloads_connection_connected(), tone: 'ok' }),
  [ConnectionStatus.UNREACHABLE]: () => ({ label: m.downloads_connection_unreachable(), tone: 'wait' }),
} satisfies Record<ConnectionStatus, () => Presentation>

export const connectionStatus = (status: ConnectionStatus): Presentation => connectionStatuses[status]()
