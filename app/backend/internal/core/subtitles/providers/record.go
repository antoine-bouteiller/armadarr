package providers

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers/internal/sqlc"
)

const authCall callKind = "auth"

type callRecord struct {
	kind    callKind
	started time.Time
	elapsed time.Duration
	failure Failure
	query   string
	count   *int
}

// WithAuth wraps one required login exchange for separate statistics. The callback must use
// its supplied context for every hop. The login still belongs to the enclosing operation for
// download admission and health. Outside a domain call, WithAuth only runs the callback.
func WithAuth(ctx context.Context, authenticate func(context.Context) error) error {
	trace, ok := ctx.Value(traceKey{}).(*callTrace)
	if !ok {
		return authenticate(ctx)
	}
	timing := &attemptTiming{}
	err := authenticate(context.WithValue(ctx, authKey{}, timing))
	started, elapsed, attempted := timing.timing()
	if attempted {
		record := callRecord{kind: authCall, started: started, elapsed: elapsed}
		if ctx.Err() != nil {
			record.failure = Unreachable
		} else if failure := safeFailure(err); failure != nil {
			record.failure = failure.Failure
		}
		trace.mu.Lock()
		trace.auth = append(trace.auth, record)
		trace.mu.Unlock()
	}
	return err
}

// SetQuotaDeadline reports a driver-qualified OpenSubtitles.com deadline from a successful
// final-allowance response, for subsequent calls only. It does not abort the current download.
// Do not call it for an unqualified status, remaining count, or reset field.
func SetQuotaDeadline(ctx context.Context, reset time.Time) {
	trace, ok := ctx.Value(traceKey{}).(*callTrace)
	if !ok || trace.account != OpenSubtitlesCom || trace.kind != downloadCall {
		return
	}
	trace.mu.Lock()
	defer trace.mu.Unlock()
	if trace.quotaUntil.Before(reset) {
		trace.quotaUntil = reset
	}
}

func (c *callTrace) snapshot() ([]callRecord, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.auth), c.quotaUntil
}

func (r callRequest) searchLabel() string {
	if r.kind == automaticSearch || r.kind == interactiveSearch {
		return strings.TrimSpace(r.query.Title + " " + r.query.Language)
	}
	return ""
}

func (p *Providers) record(ctx context.Context, id int32, auth []callRecord, operation callRecord) error {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	batch := make([]sqlc.RecordProviderCallsParams, 0, len(auth)+1)
	for _, record := range append(auth, operation) {
		batch = append(batch, sqlc.RecordProviderCallsParams{
			SubtitleProviderID: id, OccurredAt: record.started, Kind: sqlc.SubtitleProviderCallKind(record.kind), Query: record.query,
			Failure: string(record.failure), ElapsedMs: record.elapsed.Milliseconds(), ResultCount: record.count,
		})
	}
	return storageError(writeCtx, "record provider call", p.store.queries.RecordProviderCalls(writeCtx, batch).Close())
}
