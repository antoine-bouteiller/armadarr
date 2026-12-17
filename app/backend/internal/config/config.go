// Package config reads the process configuration from the environment.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Config is the process configuration.
type Config struct {
	DevListen    string
	PublicListen string
	PrivateFD    uintptr
	Access       Access
	AdminHost    string
	// NotifySocket is systemd's notification socket, empty outside a Type=notify unit.
	NotifySocket string
	Postgres     Postgres
	// EncryptionKey seals the credentials the Postgres stores hold.
	EncryptionKey []byte
	DownloadRoot  string
	VADModel      string
	TMDB          TMDB
	TVDB          TVDB
	Byparr        Byparr
	Telegram      Telegram
}

// Telegram configures notifications. Both fields are empty when they are disabled.
type Telegram struct {
	BotToken string
	ChatID   string
}

// Byparr configures the challenge solver for source requests.
type Byparr struct {
	// URL is empty when Byparr is disabled.
	URL        string
	MaxTimeout time.Duration
}

// TMDB configures title metadata.
type TMDB struct {
	Token string
	URL   string
}

// TVDB configures the aired-order episode source.
type TVDB struct {
	APIKey string
	PIN    string
	URL    string
}

// Postgres locates the database, which is reached only over its Unix socket.
type Postgres struct {
	SocketDir string
	Port      uint16
	Database  string
	Username  string
	Password  string
}

const minEncryptionKey = 32

// Access configures Cloudflare Access token verification.
type Access struct {
	TeamDomain string
	Audience   string
}

// Load reads the configuration through getenv, which is os.Getenv outside tests.
func Load(getenv func(string) string) (Config, error) {
	var cfg Config
	var err error
	if cfg.DevListen, err = loopbackListen(getenv, "ARMADARR_DEV_LISTEN"); err != nil {
		return Config{}, err
	}
	if cfg.DevListen == "" {
		if cfg.PrivateFD, err = privateFD(getenv); err != nil {
			return Config{}, err
		}
		cfg.AdminHost = strings.TrimSpace(getenv("ARMADARR_ADMIN_HOST"))
		if cfg.AdminHost == "" {
			return Config{}, errors.New("ARMADARR_ADMIN_HOST is required for the private socket")
		}
	}

	if cfg.PublicListen, err = loopbackListen(getenv, "ARMADARR_PUBLIC_LISTEN"); err != nil {
		return Config{}, err
	}
	if cfg.PublicListen != "" {
		cfg.Access.TeamDomain = getenv("ARMADARR_ACCESS_TEAM_DOMAIN")
		if !validTeamDomain(cfg.Access.TeamDomain) {
			return Config{}, errors.New("ARMADARR_ACCESS_TEAM_DOMAIN must be https://<team>.cloudflareaccess.com")
		}
		cfg.Access.Audience = getenv("ARMADARR_ACCESS_AUD")
		if strings.TrimSpace(cfg.Access.Audience) == "" {
			return Config{}, errors.New("ARMADARR_ACCESS_AUD is required with ARMADARR_PUBLIC_LISTEN")
		}
	}

	cfg.DownloadRoot = getenv("ARMADARR_DOWNLOAD_ROOT")
	if cfg.DownloadRoot != "" && !filepath.IsAbs(cfg.DownloadRoot) {
		return Config{}, errors.New("ARMADARR_DOWNLOAD_ROOT must be an absolute directory")
	}
	cfg.VADModel = getenv("ARMADARR_VAD_MODEL")
	if cfg.VADModel != "" && !filepath.IsAbs(cfg.VADModel) {
		return Config{}, errors.New("ARMADARR_VAD_MODEL must be an absolute path")
	}
	cfg.NotifySocket = getenv("NOTIFY_SOCKET")
	if cfg.Postgres, err = loadPostgres(getenv); err != nil {
		return Config{}, err
	}
	key, err := secret(getenv, "ARMADARR_ENCRYPTION_KEY")
	if err != nil {
		return Config{}, err
	}
	if len(key) < minEncryptionKey {
		return Config{}, fmt.Errorf("ARMADARR_ENCRYPTION_KEY must be at least %d bytes", minEncryptionKey)
	}
	cfg.EncryptionKey = []byte(key)

	if cfg.TMDB.Token, err = secret(getenv, "TMDB_API_TOKEN"); err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(cfg.TMDB.Token) == "" {
		return Config{}, errors.New("TMDB_API_TOKEN is required")
	}
	cfg.TMDB.URL = cmp.Or(getenv("TMDB_API_URL"), "https://api.themoviedb.org/3")
	if cfg.TVDB.APIKey, err = secret(getenv, "TVDB_API_KEY"); err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(cfg.TVDB.APIKey) == "" {
		return Config{}, errors.New("TVDB_API_KEY is required")
	}
	if cfg.TVDB.PIN, err = secret(getenv, "TVDB_PIN"); err != nil {
		return Config{}, err
	}
	cfg.TVDB.URL = cmp.Or(getenv("TVDB_API_URL"), "https://api4.thetvdb.com/v4")
	if cfg.Byparr, err = loadByparr(getenv); err != nil {
		return Config{}, err
	}
	if cfg.Telegram, err = loadTelegram(getenv); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func loadTelegram(getenv func(string) string) (Telegram, error) {
	token := getenv("TELEGRAM_BOT_TOKEN")
	if path := getenv("TELEGRAM_BOT_TOKEN_FILE"); strings.TrimSpace(path) != "" {
		raw, err := os.ReadFile(path) //nolint:gosec // the operator names the file
		if err != nil {
			return Telegram{}, errors.New("could not read TELEGRAM_BOT_TOKEN_FILE")
		}
		token = string(raw)
	}
	telegram := Telegram{BotToken: strings.TrimSpace(token), ChatID: strings.TrimSpace(getenv("TELEGRAM_CHAT_ID"))}
	switch {
	case telegram.BotToken == "" && telegram.ChatID == "":
		return Telegram{}, nil
	case telegram.BotToken == "":
		return Telegram{}, errors.New("TELEGRAM_BOT_TOKEN is required with TELEGRAM_CHAT_ID")
	case telegram.ChatID == "":
		return Telegram{}, errors.New("TELEGRAM_CHAT_ID is required with TELEGRAM_BOT_TOKEN")
	}
	return telegram, nil
}

func loadByparr(getenv func(string) string) (Byparr, error) {
	byparr := Byparr{URL: getenv("BYPARR_API_URL"), MaxTimeout: 50 * time.Second}
	if byparr.URL != "" {
		u, err := url.Parse(byparr.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(byparr.URL, "?#") || !validPort(u.Port()) {
			return Byparr{}, errors.New("BYPARR_API_URL must be an HTTP or HTTPS base URL without credentials")
		}
	}
	if raw := getenv("BYPARR_MAX_TIMEOUT_SECONDS"); raw != "" {
		seconds, err := strconv.ParseUint(raw, 10, 31)
		if err != nil || seconds == 0 {
			return Byparr{}, errors.New("BYPARR_MAX_TIMEOUT_SECONDS must be a positive integer")
		}
		byparr.MaxTimeout = time.Duration(seconds) * time.Second
	}
	return byparr, nil
}

func loadPostgres(getenv func(string) string) (Postgres, error) {
	postgres := Postgres{
		SocketDir: getenv("POSTGRES_HOST"),
		Port:      5432,
		Database:  getenv("POSTGRES_DATABASE"),
		Username:  getenv("POSTGRES_USERNAME"),
	}
	// pgx reads a comma-separated host as several hosts to try in turn.
	if !strings.HasPrefix(postgres.SocketDir, "/") || strings.Contains(postgres.SocketDir, ",") {
		return Postgres{}, errors.New("POSTGRES_HOST must be the absolute path of the PostgreSQL socket directory")
	}
	if raw := getenv("POSTGRES_PORT"); raw != "" {
		port, err := strconv.ParseUint(raw, 10, 16)
		if err != nil || port == 0 {
			return Postgres{}, errors.New("POSTGRES_PORT must be a port number")
		}
		postgres.Port = uint16(port)
	}
	if postgres.Database == "" {
		return Postgres{}, errors.New("POSTGRES_DATABASE is required")
	}
	if postgres.Username == "" {
		return Postgres{}, errors.New("POSTGRES_USERNAME is required")
	}
	var err error
	if postgres.Password, err = secret(getenv, "POSTGRES_PASSWORD"); err != nil {
		return Postgres{}, err
	}
	return postgres, nil
}

// secret reads key, or the file named by key_FILE when that is set.
func secret(getenv func(string) string, key string) (string, error) {
	path := getenv(key + "_FILE")
	if path == "" {
		return getenv(key), nil
	}
	raw, err := os.ReadFile(path) //nolint:gosec // the operator names the file
	if err != nil {
		return "", fmt.Errorf("%s_FILE: %w", key, err)
	}
	// Secret files are usually written with a trailing newline that is not part of the secret.
	return strings.TrimRight(string(raw), "\r\n"), nil
}

func validPort(raw string) bool {
	if raw == "" {
		return true
	}
	port, err := strconv.ParseUint(raw, 10, 16)
	return err == nil && port > 0
}

func loopbackListen(getenv func(string) string, key string) (string, error) {
	raw := getenv(key)
	if raw == "" {
		return "", nil
	}
	host, port, err := net.SplitHostPort(raw)
	if strings.EqualFold(host, "localhost") {
		// Bind the literal loopback address, not whatever the resolver returns.
		host = "127.0.0.1"
	}
	_, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || !net.ParseIP(host).IsLoopback() || portErr != nil {
		return "", fmt.Errorf("%s must be a loopback host:port", key)
	}
	return net.JoinHostPort(host, port), nil
}

func validTeamDomain(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || raw != "https://"+u.Host {
		return false
	}
	team, ok := strings.CutSuffix(u.Host, ".cloudflareaccess.com")
	if !ok || team == "" || len(team) > 63 || team[0] == '-' || team[len(team)-1] == '-' {
		return false
	}
	return strings.Trim(team, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

func privateFD(getenv func(string) string) (uintptr, error) {
	if getenv("LISTEN_PID") == "" {
		return 0, errors.New("ARMADARR_DEV_LISTEN is unset and LISTEN_PID is missing for the private socket")
	}
	pid, err := strconv.Atoi(getenv("LISTEN_PID"))
	if err != nil || pid != os.Getpid() {
		return 0, errors.New("LISTEN_PID must match this process for the private socket")
	}
	count, err := strconv.Atoi(getenv("LISTEN_FDS"))
	if err != nil || count < 1 {
		return 0, errors.New("LISTEN_FDS must include the private socket")
	}
	privateFD := 0
	names := strings.Split(getenv("LISTEN_FDNAMES"), ":")
	if len(names) != count {
		return 0, errors.New("LISTEN_FDNAMES must name every descriptor in LISTEN_FDS")
	}
	for i, name := range names {
		if name == "private" {
			if privateFD != 0 {
				return 0, errors.New("LISTEN_FDNAMES names more than one private socket")
			}
			privateFD = 3 + i // systemd passes descriptors starting at 3.
		}
	}
	if privateFD < 3 {
		return 0, errors.New("LISTEN_FDNAMES must include the private socket")
	}
	addr, addrErr := syscall.Getsockname(privateFD)
	_, unix := addr.(*syscall.SockaddrUnix)
	typ, typeErr := syscall.GetsockoptInt(privateFD, syscall.SOL_SOCKET, syscall.SO_TYPE)
	listening, listenErr := syscall.GetsockoptInt(privateFD, syscall.SOL_SOCKET, syscall.SO_ACCEPTCONN)
	// macOS does not implement SO_ACCEPTCONN for Unix sockets.
	acceptConnUnavailable := runtime.GOOS == "darwin" && errors.Is(listenErr, syscall.ENOPROTOOPT)
	notListening := !acceptConnUnavailable && (listenErr != nil || listening == 0)
	if addrErr != nil || !unix || typeErr != nil || typ != syscall.SOCK_STREAM || notListening {
		return 0, errors.New("LISTEN_FDS: private descriptor is not a listening Unix stream socket")
	}
	return uintptr(privateFD), nil
}
