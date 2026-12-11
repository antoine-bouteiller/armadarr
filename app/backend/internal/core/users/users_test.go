package users_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/users"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func TestEnsureAccountsShareOnePreferenceAcrossConcurrentFirstRequests(t *testing.T) {
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := users.New(pool)
	const email = "same@example.com"
	start := make(chan struct{})
	type account struct {
		id      int32
		enabled bool
		err     error
	}
	const callers = 8
	results := make(chan account, callers)
	var wg sync.WaitGroup
	for index := range callers {
		wg.Go(func() {
			<-start
			id, enabled, err := store.Ensure(t.Context(), email, func() (bool, error) { return index%2 == 0, nil })
			results <- account{id, enabled, err}
		})
	}
	close(start)
	wg.Wait()
	close(results)
	first := <-results
	if first.err != nil || first.id == 0 {
		t.Fatalf("Ensure did not create an account: %+v", first)
	}
	for result := range results {
		if result != first {
			t.Fatalf("Ensure returned different accounts: %+v, %+v", first, result)
		}
	}
	if err := store.SetAutoApprove(t.Context(), first.id, !first.enabled); err != nil {
		t.Fatal(err)
	}
	id, enabled, err := store.Ensure(t.Context(), email, func() (bool, error) { return first.enabled, errors.New("must not read the default again") })
	if err != nil || id != first.id || enabled == first.enabled {
		t.Fatalf("Ensure did not keep edited preference: id=%d, auto=%v, err=%v", id, enabled, err)
	}
}

func TestEnsureDoesNotCreateAccountWhenDefaultCannotBeRead(t *testing.T) {
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := users.New(pool)
	failure := errors.New("could not read setting")
	_, _, err = store.Ensure(t.Context(), "new@example.com", func() (bool, error) { return false, failure })
	if !errors.Is(err, failure) {
		t.Fatalf("Ensure error = %v, want %v", err, failure)
	}
	if list, err := store.List(t.Context()); err != nil || len(list) != 0 {
		t.Fatalf("failed Ensure created an account: %v, %v", list, err)
	}
}
