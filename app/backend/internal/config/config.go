// Package config reads the process configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// Config is the process configuration.
type Config struct {
	DevListen    string
	PublicListen string
	PrivateFD    uintptr
	Access       Access
	AdminHost    string
}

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
	return cfg, nil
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
	n, err := strconv.Atoi(getenv("LISTEN_FDS"))
	if err != nil || n < 1 {
		return 0, errors.New("LISTEN_FDS must include the private socket")
	}
	fd := 0
	names := strings.Split(getenv("LISTEN_FDNAMES"), ":")
	if len(names) != n {
		return 0, errors.New("LISTEN_FDNAMES must name every descriptor in LISTEN_FDS")
	}
	for i, name := range names {
		if name == "private" {
			if fd != 0 {
				return 0, errors.New("LISTEN_FDNAMES names more than one private socket")
			}
			fd = 3 + i // systemd passes descriptors starting at 3.
		}
	}
	if fd < 3 {
		return 0, errors.New("LISTEN_FDNAMES must include the private socket")
	}
	addr, addrErr := syscall.Getsockname(fd)
	_, unix := addr.(*syscall.SockaddrUnix)
	typ, typeErr := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_TYPE)
	listening, listenErr := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_ACCEPTCONN)
	// macOS does not implement SO_ACCEPTCONN for Unix sockets.
	acceptConnUnavailable := runtime.GOOS == "darwin" && errors.Is(listenErr, syscall.ENOPROTOOPT)
	notListening := !acceptConnUnavailable && (listenErr != nil || listening == 0)
	if addrErr != nil || !unix || typeErr != nil || typ != syscall.SOCK_STREAM || notListening {
		return 0, errors.New("LISTEN_FDS: private descriptor is not a listening Unix stream socket")
	}
	return uintptr(fd), nil
}
