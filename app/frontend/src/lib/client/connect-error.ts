import { Code, ConnectError } from '@connectrpc/connect'

import { m } from '@/lib/paraglide/messages'

type Messages = ReadonlyMap<Code, () => string>

const generic: Messages = new Map([
  [Code.AlreadyExists, m.common_error_already_exists],
  [Code.FailedPrecondition, m.common_error_changed],
  [Code.InvalidArgument, m.common_error_invalid],
  [Code.NotFound, m.common_error_not_found],
  [Code.Unavailable, m.common_error_unavailable],
])

/** The localized sentence for a known Connect code, or the server's message for any other. */
export const errorMessage = (error: unknown, messages: Messages = generic) => {
  const { code, rawMessage } = ConnectError.from(error)
  return messages.get(code)?.() ?? rawMessage
}
