-- name: GetSetting :one
SELECT value FROM settings WHERE key = sqlc.arg(key)::text::setting_key;

-- name: UpsertSetting :exec
INSERT INTO settings (key, value) VALUES (sqlc.arg(key)::text::setting_key, sqlc.arg(value)::text)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value;

-- name: LockTranslationSetting :exec
-- Lock the setting rather than the row, which might not exist yet.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(aad)::text, 0));
