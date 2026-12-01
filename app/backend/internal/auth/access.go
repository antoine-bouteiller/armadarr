package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
)

const (
	accessLeeway    = 60 // seconds
	accessKeysLimit = 64 << 10
)

var jwsEncoding = base64.RawURLEncoding.Strict()

type access struct {
	cfg       config.Access
	fetchKeys func() map[string]*rsa.PublicKey

	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	lastFetch time.Time
	lastMiss  time.Time
}

// NewAccess verifies Cloudflare Access tokens against the team keys.
func NewAccess(cfg config.Access, client *http.Client) Verifier {
	keysClient := &http.Client{
		Transport:     client.Transport,
		Timeout:       client.Timeout,
		CheckRedirect: noRedirect,
	}
	return &access{cfg: cfg, fetchKeys: func() map[string]*rsa.PublicKey {
		return fetchAccessKeys(cfg.TeamDomain, keysClient)
	}}
}

func (a *access) Verify(r *http.Request) (string, error) {
	assertion := r.Header.Get("Cf-Access-Jwt-Assertion")
	if assertion == "" {
		return "", errors.New("missing Access assertion")
	}
	signed, encodedSig, ok := cutSignature(assertion)
	if !ok {
		return "", errors.New("malformed Access assertion")
	}
	encodedHeader, encodedClaims, _ := strings.Cut(signed, ".")
	var header map[string]json.RawMessage
	if !decodeJWSPart(encodedHeader, &header) || claimString(header["alg"]) != "RS256" || header["crit"] != nil {
		return "", errors.New("unsupported Access assertion header")
	}
	kid := claimString(header["kid"])
	if kid == "" {
		return "", errors.New("missing Access key ID")
	}
	signature, err := jwsEncoding.DecodeString(encodedSig)
	if err != nil || len(signature) == 0 {
		return "", errors.New("malformed Access signature")
	}
	key := a.keyFor(kid)
	if key == nil {
		return "", errors.New("no usable Access signing key for assertion")
	}
	digest := sha256.Sum256([]byte(signed))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return "", errors.New("invalid Access signature")
	}

	var claims map[string]json.RawMessage
	if !decodeJWSPart(encodedClaims, &claims) {
		return "", errors.New("malformed Access claims")
	}
	if claimString(claims["iss"]) != a.cfg.TeamDomain || !hasAudience(claims["aud"], a.cfg.Audience) {
		return "", errors.New("invalid Access issuer or audience")
	}
	if !validAccessTime(claims, time.Now()) {
		return "", errors.New("expired or not yet valid Access assertion")
	}
	email := claimString(claims["email"])
	if strings.TrimSpace(email) == "" {
		return "", errors.New("missing Access email")
	}
	return strings.ToLower(email), nil
}

func cutSignature(token string) (signed, signature string, ok bool) {
	if strings.Count(token, ".") != 2 {
		return "", "", false
	}
	i := strings.LastIndexByte(token, '.')
	return token[:i], token[i+1:], true
}

func decodeJWSPart(encoded string, obj *map[string]json.RawMessage) bool {
	decoded, err := jwsEncoding.DecodeString(encoded)
	return err == nil && json.Unmarshal(decoded, obj) == nil
}

func claimString(raw json.RawMessage) string {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	return value
}

func hasAudience(raw json.RawMessage, want string) bool {
	var audience []string
	if err := json.Unmarshal(raw, &audience); err == nil {
		return slices.Contains(audience, want)
	}
	return claimString(raw) == want
}

func validAccessTime(claims map[string]json.RawMessage, now time.Time) bool {
	seconds := float64(now.Unix()) + float64(now.Nanosecond())/float64(time.Second)
	var expires float64
	if err := json.Unmarshal(claims["exp"], &expires); err != nil || expires <= seconds-accessLeeway {
		return false
	}
	if claim := claims["nbf"]; claim != nil {
		var notBefore *float64
		if err := json.Unmarshal(claim, &notBefore); err != nil || notBefore == nil || *notBefore >= seconds+accessLeeway {
			return false
		}
	}
	return true
}

func (a *access) keyFor(kid string) *rsa.PublicKey {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := time.Now()
	// First use is a regular refresh, leaving room for an immediate refresh on rotation.
	miss := !a.lastFetch.IsZero() && a.keys[kid] == nil && now.Sub(a.lastMiss) >= time.Minute
	if miss || now.Sub(a.lastFetch) >= time.Hour {
		a.lastFetch = now
		if miss {
			a.lastMiss = now
		}
		if keys := a.fetchKeys(); keys != nil {
			a.keys = keys
		}
	}
	return a.keys[kid]
}

func fetchAccessKeys(teamDomain string, client *http.Client) map[string]*rsa.PublicKey {
	// A refresh updates shared state; a caller disconnecting cannot cancel it for everyone.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, teamDomain+"/cdn-cgi/access/certs", http.NoBody)
	if err != nil {
		return nil
	}
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > accessKeysLimit {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, accessKeysLimit))
	if err != nil || (len(body) == accessKeysLimit && res.ContentLength != accessKeysLimit) {
		return nil // cannot establish the complete response fit within the read limit
	}
	var set struct{ Keys []rsaJWK }
	if err := json.Unmarshal(body, &set); err != nil || set.Keys == nil {
		return nil
	}
	keys := make(map[string]*rsa.PublicKey, len(set.Keys))
	for _, jwk := range set.Keys {
		if key := jwk.publicKey(); key != nil {
			keys[jwk.KID] = key
		}
	}
	return keys
}

type rsaJWK struct {
	KTY, KID, N, E string
}

func (j rsaJWK) publicKey() *rsa.PublicKey {
	if j.KTY != "RSA" || j.KID == "" {
		return nil
	}
	n, errN := jwsEncoding.DecodeString(j.N)
	e, errE := jwsEncoding.DecodeString(j.E)
	if errN != nil || errE != nil || len(e) == 0 || len(e) > 4 {
		return nil
	}
	modulus, exponent := new(big.Int).SetBytes(n), new(big.Int).SetBytes(e).Int64()
	if modulus.BitLen() < 1024 || modulus.Bit(0) == 0 || exponent < 3 || exponent > 1<<31-1 || exponent%2 == 0 {
		return nil
	}
	return &rsa.PublicKey{N: modulus, E: int(exponent)}
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
