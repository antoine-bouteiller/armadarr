package config_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadRejectsUnsafeListenerConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name string
		vars map[string]string
		want string
	}{
		{"development wildcard", map[string]string{"ARMADARR_DEV_LISTEN": "0.0.0.0:3000"}, "ARMADARR_DEV_LISTEN"},
		{"public wildcard", map[string]string{
			"ARMADARR_DEV_LISTEN": "127.0.0.1:0", "ARMADARR_PUBLIC_LISTEN": "[::]:3000",
			"ARMADARR_ACCESS_TEAM_DOMAIN": "https://team.cloudflareaccess.com", "ARMADARR_ACCESS_AUD": "armadarr",
		}, "ARMADARR_PUBLIC_LISTEN"},
		{"public without audience", map[string]string{
			"ARMADARR_DEV_LISTEN": "127.0.0.1:0", "ARMADARR_PUBLIC_LISTEN": "[::1]:3000",
			"ARMADARR_ACCESS_TEAM_DOMAIN": "https://team.cloudflareaccess.com",
		}, "ARMADARR_ACCESS_AUD"},
		{"non-HTTPS Access team domain", map[string]string{
			"ARMADARR_DEV_LISTEN": "127.0.0.1:0", "ARMADARR_PUBLIC_LISTEN": "[::1]:3000",
			"ARMADARR_ACCESS_TEAM_DOMAIN": "http://team.cloudflareaccess.com", "ARMADARR_ACCESS_AUD": "armadarr",
		}, "ARMADARR_ACCESS_TEAM_DOMAIN"},
		{"neither private transport", map[string]string{"PORT": "3000"}, "ARMADARR_DEV_LISTEN"},
		{"activation for another process", map[string]string{
			"ARMADARR_ADMIN_HOST": "armadarr.home",
			"LISTEN_PID":          strconv.Itoa(os.Getpid() + 1), "LISTEN_FDS": "1", "LISTEN_FDNAMES": "private",
		}, "LISTEN_PID"},
		{"wrong socket name", map[string]string{
			"ARMADARR_ADMIN_HOST": "armadarr.home",
			"LISTEN_PID":          strconv.Itoa(os.Getpid()), "LISTEN_FDS": "1", "LISTEN_FDNAMES": "other",
		}, "LISTEN_FDNAMES"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.Load(env(tc.vars))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want an error naming %s", err, tc.want)
			}
		})
	}
}

const testKey = "0123456789abcdef0123456789abcdef"

func validEnv() map[string]string {
	return map[string]string{ //nolint:gosec // Provider credentials are test fixtures.
		"ARMADARR_DEV_LISTEN":     "127.0.0.1:3000",
		"POSTGRES_HOST":           "/run/postgresql",
		"POSTGRES_DATABASE":       "armadarr",
		"POSTGRES_USERNAME":       "armadarr",
		"ARMADARR_ENCRYPTION_KEY": testKey,
		"TMDB_API_TOKEN":          "test-tmdb-token",
		"TVDB_API_KEY":            "test-tvdb-key",
	}
}

func with(base map[string]string, key, value string) map[string]string {
	vars := make(map[string]string, len(base)+1)
	for k, v := range base {
		vars[k] = v
	}
	vars[key] = value
	return vars
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadReadsDatabaseSettings(t *testing.T) {
	cfg, err := config.Load(env(with(validEnv(), "POSTGRES_PASSWORD", "hunter2")))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Postgres{
		SocketDir: "/run/postgresql", Port: 5432, Database: "armadarr", Username: "armadarr", Password: "hunter2",
	}
	if cfg.Postgres != want {
		t.Fatalf("Postgres = %+v, want %+v", cfg.Postgres, want)
	}
	if string(cfg.EncryptionKey) != testKey {
		t.Fatalf("EncryptionKey = %q, want %q", cfg.EncryptionKey, testKey)
	}
}

func TestLoadRejectsRelativeDownloadRoot(t *testing.T) {
	_, err := config.Load(env(with(validEnv(), "ARMADARR_DOWNLOAD_ROOT", "downloads")))
	if err == nil || !strings.Contains(err.Error(), "ARMADARR_DOWNLOAD_ROOT") {
		t.Fatalf("Load error = %v, want an absolute download root requirement", err)
	}
}

func TestLoadRejectsRelativeSpeechModel(t *testing.T) {
	_, err := config.Load(env(with(validEnv(), "ARMADARR_VAD_MODEL", "silero.onnx")))
	if err == nil || !strings.Contains(err.Error(), "ARMADARR_VAD_MODEL") {
		t.Fatalf("Load error = %v, want an absolute speech model path requirement", err)
	}
}

func TestLoadReadsNonDefaultPort(t *testing.T) {
	cfg, err := config.Load(env(with(validEnv(), "POSTGRES_PORT", "5433")))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Postgres.Port != 5433 {
		t.Fatalf("Port = %d, want 5433", cfg.Postgres.Port)
	}
}

func TestLoadReadsSecretsFromFiles(t *testing.T) {
	vars := with(validEnv(), "POSTGRES_PASSWORD", "ignored")
	vars["POSTGRES_PASSWORD_FILE"] = writeFile(t, "from-file\n")
	vars["ARMADARR_ENCRYPTION_KEY"] = ""
	vars["ARMADARR_ENCRYPTION_KEY_FILE"] = writeFile(t, testKey+"\n")

	cfg, err := config.Load(env(vars))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Postgres.Password != "from-file" {
		t.Fatalf("Password = %q, want the file's content without its newline", cfg.Postgres.Password)
	}
	if string(cfg.EncryptionKey) != testKey {
		t.Fatalf("EncryptionKey = %q, want the file's content without its newline", cfg.EncryptionKey)
	}
}

func TestLoadRequiresMetadataProviderCredentials(t *testing.T) {
	for _, key := range []string{"TMDB_API_TOKEN", "TVDB_API_KEY"} {
		t.Run(key, func(t *testing.T) {
			_, err := config.Load(env(with(validEnv(), key, "")))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("Load error = %v, want an error naming %s", err, key)
			}
		})
	}
}

func TestLoadDefaultsMetadataEndpointsAndLeavesPINOptional(t *testing.T) {
	cfg, err := config.Load(env(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TMDB.Token != "test-tmdb-token" || cfg.TMDB.URL != "https://api.themoviedb.org/3" {
		t.Fatal("TMDB did not use the environment token and default endpoint")
	}
	if cfg.TVDB.APIKey != "test-tvdb-key" || cfg.TVDB.PIN != "" || cfg.TVDB.URL != "https://api4.thetvdb.com/v4" {
		t.Fatal("TVDB did not use the environment key, no PIN and default endpoint")
	}
}

func TestLoadReadsMetadataCredentialsFromFilesAndConfiguredEndpoints(t *testing.T) {
	vars := validEnv()
	vars["TVDB_PIN"] = "ignored"
	vars["TMDB_API_TOKEN_FILE"] = writeFile(t, "tmdb-from-file\n")
	vars["TVDB_API_KEY_FILE"] = writeFile(t, "tvdb-from-file\r\n")
	vars["TVDB_PIN_FILE"] = writeFile(t, "tvdb-pin-from-file\n")
	vars["TMDB_API_URL"] = "http://localhost:1234/3"
	vars["TVDB_API_URL"] = "http://localhost:1235/v4"
	cfg, err := config.Load(env(vars))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TMDB.Token != "tmdb-from-file" || cfg.TMDB.URL != vars["TMDB_API_URL"] {
		t.Fatal("TMDB did not use the token file without its newline and configured endpoint")
	}
	if cfg.TVDB.APIKey != "tvdb-from-file" || cfg.TVDB.PIN != "tvdb-pin-from-file" || cfg.TVDB.URL != vars["TVDB_API_URL"] {
		t.Fatal("TVDB did not use the key and PIN files without their newlines and configured endpoint")
	}
}

func TestLoadRejectsHostsThatAreNotOneSocketDirectory(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "db.example.org", "relative/socket", "/run/postgresql,/tmp", ""} {
		t.Run(host, func(t *testing.T) {
			_, err := config.Load(env(with(validEnv(), "POSTGRES_HOST", host)))
			if err == nil || !strings.Contains(err.Error(), "POSTGRES_HOST") {
				t.Fatalf("Load error = %v, want an error naming POSTGRES_HOST", err)
			}
		})
	}
}

func TestLoadRejectsMissingOrInvalidDatabaseSettings(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"POSTGRES_PORT", "0"},
		{"POSTGRES_PORT", "65536"},
		{"POSTGRES_PORT", "postgres"},
		{"POSTGRES_DATABASE", ""},
		{"POSTGRES_USERNAME", ""},
		{"POSTGRES_PASSWORD_FILE", "/nonexistent/password"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			_, err := config.Load(env(with(validEnv(), tc.key, tc.value)))
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("Load error = %v, want an error naming %s", err, tc.key)
			}
		})
	}
}

func TestLoadRequiresEncryptionKeyOfAtLeast32Bytes(t *testing.T) {
	for name, key := range map[string]string{"missing": "", "31 bytes": testKey[:31]} {
		t.Run(name, func(t *testing.T) {
			_, err := config.Load(env(with(validEnv(), "ARMADARR_ENCRYPTION_KEY", key)))
			if err == nil || !strings.Contains(err.Error(), "ARMADARR_ENCRYPTION_KEY") {
				t.Fatalf("Load error = %v, want an error naming ARMADARR_ENCRYPTION_KEY", err)
			}
		})
	}
}

func TestLoadLeavesByparrDisabledWithTheDefaultBudget(t *testing.T) {
	cfg, err := config.Load(env(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Byparr.URL != "" || cfg.Byparr.MaxTimeout != 50*time.Second {
		t.Fatalf("Byparr = %+v, want disabled with a 50 s budget", cfg.Byparr)
	}
}

func TestLoadReadsByparrEndpointAndBudget(t *testing.T) {
	vars := with(validEnv(), "BYPARR_API_URL", "http://127.0.0.1:8191")
	vars["BYPARR_MAX_TIMEOUT_SECONDS"] = "35"
	cfg, err := config.Load(env(vars))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Byparr.URL != "http://127.0.0.1:8191" || cfg.Byparr.MaxTimeout != 35*time.Second {
		t.Fatalf("Byparr = %+v", cfg.Byparr)
	}
}

func TestLoadRejectsInvalidByparrSettings(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"BYPARR_API_URL", "127.0.0.1:8191"},
		{"BYPARR_API_URL", "/v1"},
		{"BYPARR_API_URL", "ftp://byparr.local"},
		{"BYPARR_API_URL", "http://user:secret@byparr.local"},
		{"BYPARR_API_URL", "http://byparr.local/?token=1"},
		{"BYPARR_API_URL", "http://byparr.local/#docs"},
		{"BYPARR_API_URL", "http://:8191"},
		{"BYPARR_API_URL", "http://byparr.local/?"},
		{"BYPARR_API_URL", "http://byparr.local/#"},
		{"BYPARR_API_URL", "http://byparr.local:99999"},
		{"BYPARR_MAX_TIMEOUT_SECONDS", "0"},
		{"BYPARR_MAX_TIMEOUT_SECONDS", "-5"},
		{"BYPARR_MAX_TIMEOUT_SECONDS", "1.5"},
		{"BYPARR_MAX_TIMEOUT_SECONDS", "fifty"},
		{"BYPARR_MAX_TIMEOUT_SECONDS", "99999999999999999999"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			_, err := config.Load(env(with(validEnv(), tc.key, tc.value)))
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("Load error = %v, want an error naming %s", err, tc.key)
			}
		})
	}
}

func TestLoadReadsTelegramFromEnvironmentOrTokenFile(t *testing.T) {
	vars := with(with(validEnv(), "TELEGRAM_BOT_TOKEN", "env-token"), "TELEGRAM_CHAT_ID", "-100123")
	vars["TELEGRAM_BOT_TOKEN_FILE"] = " \t"
	cfg, err := config.Load(env(vars))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Telegram.BotToken != "env-token" || cfg.Telegram.ChatID != "-100123" {
		t.Fatalf("Telegram = %+v", cfg.Telegram)
	}

	vars["TELEGRAM_BOT_TOKEN_FILE"] = writeFile(t, "file-token\n")
	cfg, err = config.Load(env(vars))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Telegram.BotToken != "file-token" {
		t.Fatalf("BotToken = %q, want the file's token", cfg.Telegram.BotToken)
	}
}

func TestLoadLeavesTelegramUnconfiguredWhenBothAreUnsetOrBlank(t *testing.T) {
	for name, vars := range map[string]map[string]string{
		"unset": validEnv(),
		"blank": with(with(validEnv(), "TELEGRAM_BOT_TOKEN", " "), "TELEGRAM_CHAT_ID", ""),
		"blank token file": with(with(validEnv(), "TELEGRAM_BOT_TOKEN_FILE", writeFile(t, "\n")),
			"TELEGRAM_CHAT_ID", " "),
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := config.Load(env(vars))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Telegram != (config.Telegram{}) {
				t.Fatalf("Telegram = %+v, want zero", cfg.Telegram)
			}
		})
	}
}

func TestLoadDoesNotEchoTelegramCredentialPassedAsFile(t *testing.T) {
	const token = "12345:example-bot-token"
	vars := with(validEnv(), "TELEGRAM_BOT_TOKEN_FILE", token)
	_, err := config.Load(env(vars))
	if err == nil || !strings.Contains(err.Error(), "TELEGRAM_BOT_TOKEN_FILE") || strings.Contains(err.Error(), token) {
		t.Fatal("expected a token file error without the supplied value")
	}
}

func TestLoadRejectsHalfConfiguredTelegram(t *testing.T) {
	for _, tc := range []struct {
		name string
		vars map[string]string
		want string
	}{
		{"chat unset", with(validEnv(), "TELEGRAM_BOT_TOKEN", "t"), "TELEGRAM_CHAT_ID"},
		{"chat blank", with(with(validEnv(), "TELEGRAM_BOT_TOKEN", "t"), "TELEGRAM_CHAT_ID", " "), "TELEGRAM_CHAT_ID"},
		{"token unset", with(validEnv(), "TELEGRAM_CHAT_ID", "1"), "TELEGRAM_BOT_TOKEN"},
		{"token blank", with(with(validEnv(), "TELEGRAM_CHAT_ID", "1"), "TELEGRAM_BOT_TOKEN", " "), "TELEGRAM_BOT_TOKEN"},
		{"token file blank", with(with(validEnv(), "TELEGRAM_CHAT_ID", "1"), "TELEGRAM_BOT_TOKEN_FILE", writeFile(t, "\n")), "TELEGRAM_BOT_TOKEN"},
		{"token file missing", with(with(validEnv(), "TELEGRAM_CHAT_ID", "1"), "TELEGRAM_BOT_TOKEN_FILE", filepath.Join(t.TempDir(), "absent")), "TELEGRAM_BOT_TOKEN_FILE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.Load(env(tc.vars))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want an error naming %s", err, tc.want)
			}
		})
	}
}
