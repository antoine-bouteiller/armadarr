import type { RequestUser } from '@/gen/armadarr/v1/requests_pb'

/** The people of the list in the order of their email. */
export const sortedUsers = (users: readonly RequestUser[]) => users.toSorted((first, second) => first.email.localeCompare(second.email))

/** The first two letters of an email's name, which stand in for a portrait. */
export const initials = (email: string) => (email.split('@')[0] ?? '').slice(0, 2).toUpperCase()
