import { Code } from '@connectrpc/connect'

import { errorMessage } from '@/lib/client/connect-error'
import { m } from '@/lib/paraglide/messages'

const messages = new Map<Code, () => string>([
  [Code.AlreadyExists, m.title_error_already_exists],
  [Code.FailedPrecondition, m.title_error_changed],
  [Code.InvalidArgument, m.title_error_invalid],
  [Code.NotFound, m.title_error_not_found],
  [Code.Unavailable, m.title_error_unavailable],
])

export const titleError = (error: unknown) => errorMessage(error, messages)
