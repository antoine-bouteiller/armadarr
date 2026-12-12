package server_test

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
)

const accessAudience = "armadarr"

var jws = base64.RawURLEncoding

type accessFixture struct {
	issuer  string
	key     *rsa.PrivateKey
	keys    atomic.Value
	outage  atomic.Bool
	fetches atomic.Int32
}

func newAccess(t *testing.T) (*accessFixture, auth.Verifier) {
	t.Helper()
	fixture := &accessFixture{key: rsaKey(t)}
	fixture.keys.Store(map[string]*rsa.PrivateKey{"current": fixture.key})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cdn-cgi/access/certs" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		fixture.fetches.Add(1)
		if fixture.outage.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		keys := make([]map[string]string, 0)
		for kid, key := range fixture.keys.Load().(map[string]*rsa.PrivateKey) {
			keys = append(keys, map[string]string{
				"kty": "RSA", "kid": kid,
				"n": jws.EncodeToString(key.N.Bytes()), "e": jws.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
			})
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"keys": keys}); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(srv.Close)
	fixture.issuer = srv.URL
	return fixture, auth.NewAccess(config.Access{TeamDomain: srv.URL, Audience: accessAudience}, srv.Client())
}

func rsaKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func (f *accessFixture) claims() map[string]any {
	return map[string]any{
		"iss": f.issuer, "aud": []string{"another-app", accessAudience},
		"exp": time.Now().Add(5 * time.Minute).Unix(), "email": "Ana@Example.com",
	}
}

func accessToken(t *testing.T, key *rsa.PrivateKey, kid, alg string, claims map[string]any) string {
	t.Helper()
	encode := func(value any) string {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return jws.EncodeToString(encoded)
	}
	input := encode(map[string]string{"alg": alg, "kid": kid}) + "." + encode(claims)
	var signature []byte
	switch alg {
	case "RS256":
		digest := sha256.Sum256([]byte(input))
		var err error
		signature, err = rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
	case "HS256":
		mac := hmac.New(sha256.New, x509.MarshalPKCS1PublicKey(&key.PublicKey))
		_, _ = mac.Write([]byte(input))
		signature = mac.Sum(nil)
	case "none":
	default:
		t.Fatalf("unexpected test signing algorithm %q", alg)
	}
	return input + "." + jws.EncodeToString(signature)
}

func requirePublicSession(t *testing.T, srv *httptest.Server, token string) {
	t.Helper()
	client := armadarrv1connect.NewSessionServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL+"/api")))
	ctx, info := connect.NewClientContext(t.Context())
	info.RequestHeader().Set("Cf-Access-Jwt-Assertion", token)
	res, err := client.GetSession(ctx, &armadarrv1.GetSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if res.GetSurface() != armadarrv1.Surface_SURFACE_PUBLIC || res.GetLogin() != "ana@example.com" {
		t.Fatalf("GetSession = %v, want public and ana@example.com", res)
	}
}

func TestAccessAuthenticatesValidAndRotatedKeys(t *testing.T) {
	fixture, verifier := newAccess(t)
	srv := httptest.NewServer(server.Public(fstest.MapFS{}, verifier, builtinServices(t)))
	t.Cleanup(srv.Close)
	if got := fixture.fetches.Load(); got != 0 {
		t.Fatalf("key fetches before first request = %d, want 0", got)
	}
	requirePublicSession(t, srv, accessToken(t, fixture.key, "current", "RS256", fixture.claims()))
	if got := fixture.fetches.Load(); got != 1 {
		t.Fatalf("key fetches after first request = %d, want 1", got)
	}
	t.Run("not before within leeway", func(t *testing.T) {
		claims := fixture.claims()
		claims["nbf"] = float64(time.Now().Add(59*time.Second).UnixNano()) / float64(time.Second)
		requirePublicSession(t, srv, accessToken(t, fixture.key, "current", "RS256", claims))
	})
	newKey := rsaKey(t)
	fixture.keys.Store(map[string]*rsa.PrivateKey{"current": fixture.key, "rotated": newKey})
	requirePublicSession(t, srv, accessToken(t, newKey, "rotated", "RS256", fixture.claims()))
}

func TestAccessRefusesUnprovenIdentity(t *testing.T) {
	fixture, verifier := newAccess(t)
	handler := server.Public(fstest.MapFS{}, verifier, builtinServices(t))
	outsideKey := rsaKey(t)
	for _, tc := range []struct {
		name   string
		alg    string
		key    *rsa.PrivateKey
		change func(map[string]any)
	}{
		{"cookie only", "RS256", fixture.key, nil},
		{"Tailscale identity only", "RS256", fixture.key, nil},
		{"outside key", "RS256", outsideKey, nil},
		{"HS256 with public key", "HS256", fixture.key, nil},
		{"unsigned", "none", fixture.key, nil},
		{"wrong audience", "RS256", fixture.key, func(c map[string]any) { c["aud"] = []string{"different-app"} }},
		{"wrong issuer", "RS256", fixture.key, func(c map[string]any) { c["iss"] = "https://another-team.cloudflareaccess.com" }},
		{"expired", "RS256", fixture.key, func(c map[string]any) { c["exp"] = time.Now().Add(-61 * time.Second).Unix() }},
		{"not yet valid", "RS256", fixture.key, func(c map[string]any) {
			c["nbf"] = float64(time.Now().Add(61*time.Second).UnixNano()) / float64(time.Second)
		}},
		{"missing email", "RS256", fixture.key, func(c map[string]any) { delete(c, "email") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := fixture.claims()
			if tc.change != nil {
				tc.change(claims)
			}
			token := accessToken(t, tc.key, "current", tc.alg, claims)
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api"+armadarrv1connect.SessionServiceGetSessionProcedure, http.NoBody)
			switch tc.name {
			case "cookie only":
				req.Header.Set("Cookie", "CF_Authorization="+token)
			case "Tailscale identity only":
				req.Header.Set("Tailscale-User", "ana@example.com")
			default:
				req.Header.Set("Cf-Access-Jwt-Assertion", token)
			}
			requireUnauthorized(t, handler, req)
		})
	}
}

func TestAccessRetainsCachedKeysAndThrottlesMissesDuringOutage(t *testing.T) {
	fixture, verifier := newAccess(t)
	handler := server.Public(fstest.MapFS{}, verifier, builtinServices(t))
	known := accessToken(t, fixture.key, "current", "RS256", fixture.claims())
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	requirePublicSession(t, srv, known)
	fixture.outage.Store(true)
	for _, kid := range []string{"unknown", "another-unknown"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api"+armadarrv1connect.SessionServiceGetSessionProcedure, http.NoBody)
		req.Header.Set("Cf-Access-Jwt-Assertion", accessToken(t, fixture.key, kid, "RS256", fixture.claims()))
		requireUnauthorized(t, handler, req)
	}
	if got := fixture.fetches.Load(); got != 2 {
		t.Errorf("key fetches = %d, want 2 (first use and one miss)", got)
	}
	requirePublicSession(t, srv, known)
}

func TestAccessRequiresProofForAssetsAndHealth(t *testing.T) {
	f, verifier := newAccess(t)
	f.outage.Store(true)
	handler := server.Public(fstest.MapFS{"assets/index.js": {Data: []byte("client")}}, verifier, builtinServices(t))
	for _, path := range []string{"/assets/index.js", "/api" + armadarrv1connect.HealthServiceCheckProcedure} {
		for _, token := range []string{"", accessToken(t, f.key, "current", "RS256", f.claims())} {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
			if token != "" {
				req.Header.Set("Cf-Access-Jwt-Assertion", token)
			}
			requireUnauthorized(t, handler, req)
		}
	}
}

func requireUnauthorized(t *testing.T, handler http.Handler, req *http.Request) {
	t.Helper()
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized || res.Body.String() != "Unauthorized\n" {
		t.Errorf("%s %s = %d %q, want generic 401", req.Method, req.URL.Path, res.Code, res.Body.String())
	}
}
