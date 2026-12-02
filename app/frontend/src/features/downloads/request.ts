import { ConnectError } from '@connectrpc/connect'

/** The message a failed Connect call carries, without the `[code]` prefix of `ConnectError.message`. */
export const errorMessage = (error: unknown) => ConnectError.from(error).rawMessage
