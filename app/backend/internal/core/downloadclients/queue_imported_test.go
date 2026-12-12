package downloadclients

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

func TestPreparedImportedRemovalChecksLiveIdentityAndStatus(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*importedRemoval)
		retry  bool
	}{
		{"re-added during the manifest read", func(f *importedRemoval) {
			f.readFiles = func() { f.live.AddedAt = f.item.AddedAt.Add(time.Second) }
		}, true},
		{"renamed", func(f *importedRemoval) { f.live.Name = "Renamed movie" }, true},
		{"recategorized", func(f *importedRemoval) { f.live.Category = "personal" }, true},
		{"checking", func(f *importedRemoval) { f.live.Status = Checking }, true},
		{"absent", func(f *importedRemoval) { f.live = Item{} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := setupImportedRemoval(t)
			tc.change(fixture)
			prepared, err := fixture.remove(t)
			present := fixture.gate.Present(fixture.clientID, fixture.item.ID)
			if (err != nil) != tc.retry || fixture.deleted || !present || (!tc.retry && prepared) {
				t.Fatalf("prepared = %t, error = %v, deleted = %t, activity present = %t; want retry = %t", prepared, err, fixture.deleted, present, tc.retry)
			}
			if tc.name == "checking" {
				// Recovery happens at the client without any intermediate queue poll.
				fixture.live.Status = Completed
				prepared, err = fixture.remove(t)
				present = fixture.gate.Present(fixture.clientID, fixture.item.ID)
				if !prepared || err != nil || !fixture.deleted || present {
					t.Fatalf("recheck after recovery: prepared = %t, error = %v, deleted = %t, activity present = %t", prepared, err, fixture.deleted, present)
				}
			}
		})
	}
}

func TestPreparedImportedRemovalChecksFreshManifest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Manifest)
		retry  bool
	}{
		{"moved", func(m *Manifest) { m.SavePath = "/downloads/moved" }, true},
		{"wanted file renamed", func(m *Manifest) { m.Files[0].Name = "renamed.mkv" }, true},
		{"wanted file changed size", func(m *Manifest) { m.Files[0].Size++ }, true},
		{"wanted file incomplete", func(m *Manifest) { m.Files[0].Progress = 0.9 }, true},
		{"newly wanted file", func(m *Manifest) { m.Files[1].Priority = 1 }, true},
		{"complete skipped subtitle changed", func(m *Manifest) { m.Files[1].Progress = 0.9 }, true},
		{"equivalent selection", func(m *Manifest) {
			m.Files[0].Priority = 7
			m.Files[2].Progress = 0.6
			slices.Reverse(m.Files)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := setupImportedRemoval(t)
			tc.change(&fixture.manifest)
			prepared, err := fixture.remove(t)
			present := fixture.gate.Present(fixture.clientID, fixture.item.ID)
			if (err != nil) != tc.retry || prepared != !tc.retry || fixture.deleted != !tc.retry || present != tc.retry {
				t.Fatalf("prepare = %t, error = %v, deleted = %t, activity present = %t; want retry = %t", prepared, err, fixture.deleted, present, tc.retry)
			}
		})
	}
}

func TestPreparedImportedRemovalRefusesReplacementSession(t *testing.T) {
	fixture := setupImportedRemoval(t)
	ctx := t.Context()
	if err := fixture.gate.WithClient(ctx, fixture.clientID, func(locked *activity.Locked) error {
		action, err := fixture.queue.PrepareImportedRemoval(ctx, fixture.clientID, fixture.sessionID, fixture.item, fixture.inspected, locked)
		if err != nil || action == nil || fixture.deleted {
			t.Fatalf("prepare removal: action ready = %t, error = %v, already deleted = %t", action != nil, err, fixture.deleted)
		}
		fixture.queue.mu.Lock()
		fixture.queue.clients[fixture.clientID].state.SessionID = uuid.New()
		fixture.queue.mu.Unlock()
		if err := action(); !errors.Is(err, ErrSessionChanged) || fixture.deleted {
			t.Fatalf("dispatch after session replacement: error = %v, deleted = %t", err, fixture.deleted)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type importedRemoval struct {
	queue               *Queue
	gate                *activity.Store
	clientID            int32
	sessionID           uuid.UUID
	item, live          Item
	inspected, manifest Manifest
	readFiles           func()
	deleted             bool
}

func setupImportedRemoval(t *testing.T) *importedRemoval {
	t.Helper()
	ctx := t.Context()
	store := newQueueTestStore(t)
	client := createActivityClient(t, store)
	movieID := createActivityMovie(t, store)
	fixture := &importedRemoval{
		queue: NewQueue(store, nil, nil), gate: activity.NewStore(store.pool), clientID: client.ID, sessionID: uuid.New(),
		item: Item{ID: "imported", Name: "The tracked movie", Category: "films", AddedAt: time.Unix(123, 0), Status: Completed},
		manifest: Manifest{SavePath: "/downloads/movie", Files: []ManifestFile{
			{Name: "movie.mkv", Size: 100, Priority: 1, Progress: 1},
			{Name: "movie.en.srt", Size: 25, Priority: 0, Progress: 1},
			{Name: "extra.mkv", Size: 50, Priority: 0, Progress: 0.5},
		}},
	}
	fixture.live = fixture.item
	fixture.queue.SetActivity(fixture.gate, func() activity.Identify {
		return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
			return activity.Identification{Media: activity.Media{MovieID: movieID}}, nil
		}
	})
	session := cleanupSession{queueSession: queueSession{
		poll: func(context.Context) ([]Item, error) { return []Item{fixture.item}, nil },
		files: func(_ context.Context, id string) (Manifest, error) {
			if id != fixture.item.ID {
				t.Fatalf("Files got ID %q, want %q", id, fixture.item.ID)
			}
			if fixture.readFiles != nil {
				fixture.readFiles()
			}
			return Manifest{SavePath: fixture.manifest.SavePath, Files: slices.Clone(fixture.manifest.Files)}, nil
		},
		delete: func(_ context.Context, ids []string, files bool) error {
			if !slices.Equal(ids, []string{fixture.item.ID}) || !files {
				t.Fatalf("Delete(%v, files=%v), want only the inspected torrent and its data", ids, files)
			}
			fixture.deleted = true
			return nil
		},
	}, live: func() []Item {
		if fixture.live.ID == "" {
			return nil
		}
		return []Item{fixture.live}
	}}
	poller := &clientPoller{config: client, session: session, state: ClientState{SessionID: fixture.sessionID}}
	fixture.queue.clients[client.ID] = poller
	if err := fixture.queue.poll(ctx, client, poller, session, fixture.sessionID); err != nil {
		t.Fatal(err)
	}
	fixture.item = fixture.queue.Snapshot()[0].Items[0]
	if fixture.item.Link == nil {
		t.Fatal("completed torrent was not linked")
	}
	var err error
	fixture.inspected, err = fixture.queue.Files(ctx, client.ID, fixture.sessionID, fixture.item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.gate.WithClient(ctx, client.ID, func(locked *activity.Locked) error {
		return pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
			return locked.RecordImport(ctx, tx, fixture.sessionID, *fixture.item.Link, "movie.mkv", activity.ImportTarget{MovieID: movieID})
		})
	}); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func (f *importedRemoval) remove(t *testing.T) (bool, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var prepared bool
	err := f.gate.WithClient(ctx, f.clientID, func(locked *activity.Locked) error {
		action, err := f.queue.PrepareImportedRemoval(ctx, f.clientID, f.sessionID, f.item, f.inspected, locked)
		prepared = action != nil
		if err != nil || action == nil {
			return err
		}
		return action()
	})
	return prepared, err
}
