import { Surface } from '@/gen/armadarr/v1/session_pb'

const requests = '/requests'

// Service access is enforced by the listener, not by the route allowlist.
export const isVisibleOn = (surface: Surface, path: string) => surface === Surface.PRIVATE || path === requests

export const startLink = (surface: Surface) =>
  surface === Surface.PRIVATE ? { href: '/', label: 'Go to Today' } : { href: requests, label: 'Go to Requests' }
