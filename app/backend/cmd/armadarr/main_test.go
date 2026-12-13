package main

import (
	"math"
	"runtime/debug"
	"strconv"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

const testEncryptionKey = "armadarr-test-key-0123456789abcdef"

// databaseEnv supplies test startup settings for db.
func databaseEnv(db config.Postgres) map[string]string {
	return map[string]string{ //nolint:gosec // Provider credentials are test fixtures.
		"POSTGRES_HOST":           db.SocketDir,
		"POSTGRES_PORT":           strconv.Itoa(int(db.Port)),
		"POSTGRES_DATABASE":       db.Database,
		"POSTGRES_USERNAME":       db.Username,
		"ARMADARR_ENCRYPTION_KEY": testEncryptionKey,
		"TMDB_API_TOKEN":          "test-tmdb-token",
		"TVDB_API_KEY":            "test-tvdb-key",
		// A developer's environment must not override the test credentials.
		"POSTGRES_PASSWORD":            "",
		"POSTGRES_PASSWORD_FILE":       "",
		"ARMADARR_ENCRYPTION_KEY_FILE": "",
		"TMDB_API_TOKEN_FILE":          "",
		"TVDB_API_KEY_FILE":            "",
		"TVDB_PIN":                     "",
		"TVDB_PIN_FILE":                "",
		"TELEGRAM_BOT_TOKEN":           "",
		"TELEGRAM_BOT_TOKEN_FILE":      "",
		"TELEGRAM_CHAT_ID":             "",
	}
}

func TestMemoryLimitDefaultsUnlessGOMEMLIMITIsSet(t *testing.T) {
	prev := debug.SetMemoryLimit(math.MaxInt64)
	t.Cleanup(func() { debug.SetMemoryLimit(prev) })

	applyMemoryLimit(func(key string) string {
		if key == "GOMEMLIMIT" {
			return "1GiB"
		}
		return ""
	})
	if got := debug.SetMemoryLimit(-1); got != math.MaxInt64 {
		t.Fatalf("with GOMEMLIMIT set, limit = %d, want it untouched", got)
	}

	applyMemoryLimit(func(string) string { return "" })
	if got := debug.SetMemoryLimit(-1); got != defaultMemoryLimit {
		t.Fatalf("without GOMEMLIMIT, limit = %d, want %d", got, defaultMemoryLimit)
	}
}
