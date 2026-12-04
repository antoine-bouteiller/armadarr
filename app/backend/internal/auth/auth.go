// Package auth verifies caller identity and carries it in the HTTP request context.
package auth

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"unicode"
)

// Surface identifies the listener that admitted the caller.
type Surface int

const (
	// Public is the Access-authenticated surface.
	Public Surface = iota + 1
	// Private is the Caddy-admitted or development surface.
	Private
)

// Identity is the login and surface established for the current request.
type Identity struct {
	Surface Surface
	Login   string
}

type identityKey struct{}

// FromContext returns the verified request identity, if present.
func FromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(identityKey{}).(Identity)
	return identity, ok
}

// Require answers 401 on refusal, and otherwise passes the identity to next.
func Require(surface Surface, v Verifier, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		login, err := v.Verify(r)
		if err != nil || login == "" {
			reason := "missing verified login"
			if err != nil {
				message := err.Error()
				reason = strings.Map(func(r rune) rune {
					if !unicode.IsPrint(r) {
						return '?'
					}
					return r
				}, message[:min(len(message), 128)])
			}
			slog.WarnContext(r.Context(), "authentication refused", "reason", reason, "address", callerAddress(surface, r))
			http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
			return
		}
		ctx := context.WithValue(r.Context(), identityKey{}, Identity{Surface: surface, Login: login})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func callerAddress(s Surface, r *http.Request) string {
	if s == Private {
		if raw := lastForwardedFor(r); raw == "" {
			return "(missing)"
		} else if ip, err := netip.ParseAddr(raw); err == nil && ip.Zone() == "" {
			return ip.String()
		}
	} else if remote, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return netip.AddrPortFrom(remote.Addr().WithZone(""), remote.Port()).String()
	}
	return "(invalid)"
}

func lastForwardedFor(r *http.Request) string {
	values := r.Header.Values("X-Forwarded-For")
	if len(values) == 0 {
		return ""
	}
	last := values[len(values)-1]
	return strings.TrimSpace(last[strings.LastIndexByte(last, ',')+1:])
}

// Verifier returns the caller's login or an error naming why the request was refused.
type Verifier interface {
	Verify(r *http.Request) (login string, err error)
}

type dev struct{}

// Dev admits every request as dev.
func Dev() Verifier { return dev{} }

func (dev) Verify(*http.Request) (string, error) { return "dev", nil }
