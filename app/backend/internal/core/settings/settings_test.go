package settings_test

import (
	"reflect"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
)

type shape struct {
	Names []string       `json:"names"`
	Count int            `json:"count"`
	Extra map[string]int `json:"extra,omitempty"`
}

var key = settings.JSON[shape]("profiles.trash_sync")

func TestMissingKeyReadsAsZeroValue(t *testing.T) {
	store, _ := newStore(t)

	got, err := key.Get(t.Context(), store)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, shape{}) {
		t.Fatalf("Get = %+v, want zero value", got)
	}
}

func TestSetThenGetRoundTripsAndOverwrites(t *testing.T) {
	store, pool := newStore(t)
	first := shape{Names: []string{"a", "b"}, Count: 2, Extra: map[string]int{"x": 1}}

	if err := key.Set(t.Context(), store, first); err != nil {
		t.Fatal(err)
	}
	got, err := key.Get(t.Context(), store)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, first) {
		t.Fatalf("Get = %+v, want %+v", got, first)
	}

	if err := key.Set(t.Context(), store, shape{Count: 7}); err != nil {
		t.Fatal(err)
	}
	if got, _ := key.Get(t.Context(), store); got.Count != 7 || len(got.Names) != 0 {
		t.Fatalf("after overwrite Get = %+v", got)
	}
	var rows int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM settings").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("rows = %d, want 1", rows)
	}
}

func TestKeysAreIndependent(t *testing.T) {
	store, _ := newStore(t)
	other := settings.JSON[int]("library.naming")

	if err := key.Set(t.Context(), store, shape{Count: 1}); err != nil {
		t.Fatal(err)
	}
	if got, err := other.Get(t.Context(), store); err != nil || got != 0 {
		t.Fatalf("other key = %d, %v", got, err)
	}
}

func TestUnknownKeyFailsOnSet(t *testing.T) {
	store, _ := newStore(t)

	if err := settings.JSON[int]("no.such.key").Set(t.Context(), store, 1); err == nil {
		t.Fatal("Set on an unknown key succeeded")
	}
}

func TestMalformedStoredValueIsAnError(t *testing.T) {
	store, pool := newStore(t)
	if _, err := pool.Exec(t.Context(), "INSERT INTO settings VALUES ('profiles.trash_sync', 'not json')"); err != nil {
		t.Fatal(err)
	}

	if _, err := key.Get(t.Context(), store); err == nil {
		t.Fatal("Get decoded malformed JSON")
	}
}

func TestWithTxWritesCommitOrRollbackWithTheTransaction(t *testing.T) {
	store, pool := newStore(t)

	transaction, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := key.Set(t.Context(), store.WithTx(transaction), shape{Count: 5}); err != nil {
		t.Fatal(err)
	}
	if got, _ := key.Get(t.Context(), store.WithTx(transaction)); got.Count != 5 {
		t.Fatalf("read inside the transaction = %+v", got)
	}
	if got, _ := key.Get(t.Context(), store); got.Count != 0 {
		t.Fatalf("uncommitted write visible outside: %+v", got)
	}
	if err := transaction.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := key.Get(t.Context(), store); got.Count != 0 {
		t.Fatalf("rolled back write persisted: %+v", got)
	}

	transaction, err = pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := key.Set(t.Context(), store.WithTx(transaction), shape{Count: 9}); err != nil {
		t.Fatal(err)
	}
	if err := transaction.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := key.Get(t.Context(), store); got.Count != 9 {
		t.Fatalf("committed write = %+v", got)
	}
}
