package auth

import (
	"errors"
	"net"
	"net/http"
	"strings"
)

type caddy struct{ host string }

// NewCaddy trusts the Tailscale-User login that Caddy sets after authenticating the caller.
// Use it only on the private Unix socket, which only Caddy can reach.
func NewCaddy(host string) Verifier { return caddy{host: host} }

func (c caddy) Verify(r *http.Request) (string, error) {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if host == "" || host != c.host {
		return "", errors.New("unexpected admin host")
	}
	values := r.Header.Values("Tailscale-User")
	if len(values) != 1 {
		return "", errors.New("expected exactly one Tailscale-User header")
	}
	login := strings.TrimSpace(values[0])
	if login == "" || strings.Contains(login, ",") {
		return "", errors.New("Tailscale-User must be one nonempty login")
	}
	return login, nil
}
