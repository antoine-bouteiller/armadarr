import { ConnectError } from '@connectrpc/connect'

/** The message the server sent, without Connect's `[code]` prefix. */
export const connectMessage = (error: unknown) => ConnectError.from(error).rawMessage
