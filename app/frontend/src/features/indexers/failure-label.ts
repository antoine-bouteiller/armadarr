import { IndexerFailure } from '@/gen/armadarr/v1/indexers_pb'
import { m } from '@/lib/paraglide/messages'

const failureLabels = new Map([
  [IndexerFailure.BLOCKED, () => m.indexers_failure_blocked()],
  [IndexerFailure.INVALID_RESPONSE, () => m.indexers_failure_invalid_response()],
  [IndexerFailure.RATE_LIMITED, () => m.indexers_failure_rate_limited()],
  [IndexerFailure.UNAUTHORIZED, () => m.indexers_failure_unauthorized()],
  [IndexerFailure.UNREACHABLE, () => m.indexers_failure_unreachable()],
])

/** Describes a site failure, or returns undefined for success and unknown values. */
export const failureLabel = (failure: IndexerFailure) => failureLabels.get(failure)?.()
