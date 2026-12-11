import type { HandleClientError } from '@sveltejs/kit/hooks'

import { m } from '@/lib/paraglide/messages'

// SvelteKit's fallback for an unexpected error is English; app and framework errors keep their own message.
export const handleError: HandleClientError = ({ kind }) => (kind === 'unknown' ? { message: m.routes_error_unexpected() } : undefined)
