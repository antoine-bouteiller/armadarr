package settings_test

import (
	"errors"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func TestPlexLinkRequiresTheRightKeyAndSetting(t *testing.T) {
	ctx := t.Context()
	store, pool := newStore(t)
	cipher, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	link := settings.PlexLink{ClientIdentifier: "id", AccountToken: "account"}
	if err := store.SetPlexLink(ctx, cipher, link); err != nil {
		t.Fatal(err)
	}
	got, err := store.PlexLink(ctx, cipher)
	if err != nil || got != link {
		t.Fatalf("round trip: %v, %v", got, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE settings SET value=$1 WHERE key='plex.link'`, cipher.Seal([]byte(`{}`), "settings.value:subtitles.translation")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PlexLink(ctx, cipher); !errors.Is(err, secrets.ErrUndecryptable) {
		t.Fatalf("foreign setting: %v", err)
	}
}
