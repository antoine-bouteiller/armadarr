package secrets_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func newCipher(t *testing.T, fill byte, size int) *secrets.Cipher {
	t.Helper()

	c, err := secrets.New(bytes.Repeat([]byte{fill}, size))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	return c
}

func TestSealOpenRoundTrip(t *testing.T) {
	t.Parallel()

	cipher := newCipher(t, 1, 32)
	plaintext := []byte("hunter2")

	first := cipher.Seal(plaintext, "t.c:1")
	second := cipher.Seal(plaintext, "t.c:1")

	if !strings.HasPrefix(first, "v1:") {
		t.Errorf("sealed value %q lacks v1: prefix", first)
	}

	if first == second {
		t.Error("two seals of the same plaintext are identical")
	}

	got, err := cipher.Open(first, "t.c:1")
	if err != nil || !bytes.Equal(got, plaintext) {
		t.Errorf("Open = %q, %v; want %q", got, err, plaintext)
	}
}

// TestOpensValueSealedByEarlierVersion fails when the key derivation or the sealed format changes,
// which would make every stored credential unreadable.
func TestOpensValueSealedByEarlierVersion(t *testing.T) {
	t.Parallel()

	const sealed = "v1:NrIJO/l9jDfYo6o/BsU+aEVzQ9y6ixP695twd2APEB7AlmY="

	got, err := newCipher(t, 1, 32).Open(sealed, "t.c:1")
	if err != nil || string(got) != "hunter2" {
		t.Errorf("Open = %q, %v; want hunter2", got, err)
	}
}

func TestEmptyPlaintextRoundTrips(t *testing.T) {
	t.Parallel()

	c := newCipher(t, 1, 32)

	got, err := c.Open(c.Seal(nil, "t.c:1"), "t.c:1")
	if err != nil || len(got) != 0 {
		t.Errorf("Open = %q, %v; want empty", got, err)
	}
}

func TestOpenFailsWithErrUndecryptable(t *testing.T) {
	t.Parallel()

	cipher := newCipher(t, 1, 32)
	sealed := cipher.Seal([]byte("secret"), "t.c:1")

	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, "v1:"))
	if err != nil {
		t.Fatal(err)
	}

	raw[len(raw)-1] ^= 1
	tampered := "v1:" + base64.StdEncoding.EncodeToString(raw)

	truncated := "v1:" + base64.StdEncoding.EncodeToString(raw[:5])

	tests := map[string]struct {
		cipher *secrets.Cipher
		sealed string
		aad    string
	}{
		"wrong aad":      {cipher, sealed, "t.c:2"},
		"wrong key":      {newCipher(t, 2, 32), sealed, "t.c:1"},
		"changed byte":   {cipher, tampered, "t.c:1"},
		"no prefix":      {cipher, strings.TrimPrefix(sealed, "v1:"), "t.c:1"},
		"invalid base64": {cipher, "v1:!!!", "t.c:1"},
		"truncated":      {cipher, truncated, "t.c:1"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, err := tt.cipher.Open(tt.sealed, tt.aad); !errors.Is(err, secrets.ErrUndecryptable) {
				t.Errorf("Open error = %v; want ErrUndecryptable", err)
			}
		})
	}
}

func TestNewKeyLength(t *testing.T) {
	t.Parallel()

	if _, err := secrets.New(make([]byte, 31)); err == nil {
		t.Error("New with 31-byte key succeeded")
	}

	if _, err := secrets.New(make([]byte, 64)); err != nil {
		t.Errorf("New with 64-byte key: %v", err)
	}
}
