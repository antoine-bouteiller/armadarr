-- name: ListTaskRuns :many
SELECT name, started_at, finished_at, failures FROM task_runs;

-- name: UpsertTaskRun :exec
INSERT INTO task_runs (name, started_at, finished_at, failures)
VALUES ($1, $2, $3, $4)
ON CONFLICT (name) DO UPDATE
SET started_at = EXCLUDED.started_at, finished_at = EXCLUDED.finished_at, failures = EXCLUDED.failures;

-- name: ListRunOutcomes :many
SELECT sqlc.embed(task_runs), issues.id, issues.subject, issues.reason, issues.message,
       issues.first_seen_at, issues.dismissed_at, issues.notified_at
FROM task_runs
LEFT JOIN issues ON issues.source = task_runs.name::text::issue_source AND issues.scope = 'run'
WHERE task_runs.name = ANY(sqlc.arg(names)::text[]::task_name[]);

-- name: ListIssues :many
SELECT id, source, scope, subject, reason, message, first_seen_at, dismissed_at, notified_at
FROM issues
WHERE sqlc.arg(include_dismissed)::boolean OR dismissed_at IS NULL
ORDER BY first_seen_at DESC, id DESC;

-- name: ListPendingIssues :many
SELECT id, source, scope, subject, reason, message, first_seen_at, dismissed_at, notified_at
FROM issues
WHERE dismissed_at IS NULL AND notified_at IS NULL
ORDER BY first_seen_at, id;

-- name: DismissIssue :execrows
UPDATE issues SET dismissed_at = COALESCE(dismissed_at, $2) WHERE id = $1;

-- name: RestoreIssue :execrows
UPDATE issues SET dismissed_at = NULL WHERE id = $1;

-- name: MarkNotified :exec
UPDATE issues SET notified_at = $3 WHERE id = $1 AND first_seen_at = $2;

-- name: DeleteIssuesOutside :exec
DELETE FROM issues
WHERE source = $1 AND scope = $2 AND subject <> ALL(sqlc.arg(subjects)::text[]);

-- name: UpsertIssues :exec
-- A row already holding the issue's reason and message is left untouched, so repeating a reconcile
-- writes nothing. A changed reason clears dismissal and notification and advances the timestamp
-- used by MarkNotified even when the clock has not advanced.
INSERT INTO issues (source, scope, subject, reason, message, first_seen_at)
SELECT sqlc.arg(source)::issue_source, sqlc.arg(scope)::text,
       incoming.subject, incoming.reason, incoming.message, sqlc.arg(seen_at)::timestamptz
FROM (
    SELECT unnest(sqlc.arg(subjects)::text[]) AS subject,
           unnest(sqlc.arg(reasons)::text[])::issue_reason AS reason,
           unnest(sqlc.arg(messages)::text[]) AS message
) AS incoming
WHERE NOT EXISTS (
    SELECT 1 FROM issues
    WHERE source = sqlc.arg(source) AND scope = sqlc.arg(scope) AND subject = incoming.subject
      AND reason = incoming.reason AND message = incoming.message
)
ON CONFLICT (source, scope, subject) DO UPDATE
SET reason = EXCLUDED.reason,
    message = EXCLUDED.message,
    first_seen_at = CASE WHEN issues.reason = EXCLUDED.reason THEN issues.first_seen_at
                         ELSE GREATEST(EXCLUDED.first_seen_at, issues.first_seen_at + interval '1 microsecond') END,
    dismissed_at = CASE WHEN issues.reason = EXCLUDED.reason THEN issues.dismissed_at END,
    notified_at = CASE WHEN issues.reason = EXCLUDED.reason THEN issues.notified_at END
WHERE issues.reason <> EXCLUDED.reason OR issues.message <> EXCLUDED.message;

-- name: LockScope :exec
-- Serializes reconciles of one (source, scope) until the transaction ends. A hash collision only
-- makes two scopes wait for each other.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(source)::text || E'\x1f' || sqlc.arg(scope)::text, 0));
