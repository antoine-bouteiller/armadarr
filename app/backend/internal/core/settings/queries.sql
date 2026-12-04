-- name: GetSetting :one
SELECT value FROM settings WHERE key = sqlc.arg(key)::text::setting_key;

-- name: UpsertSetting :exec
INSERT INTO settings (key, value) VALUES (sqlc.arg(key)::text::setting_key, sqlc.arg(value)::text)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value;
