package profiles

import (
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func openProfiles(t *testing.T) (*Store, *pgxpool.Pool) {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return NewStore(pool), pool
}

func execTest(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

func testGuide() (*trash.Guide, KindSelection) {
	items := []trash.Item{{Name: "WEBDL-1080p", Allowed: true}}
	return &trash.Guide{
		Commit: "before",
		Movie: trash.Kind{
			Profiles: map[string]trash.Profile{
				"p1": {ID: "p1", Name: "Profile One", Cutoff: "WEBDL-1080p", Items: items, FormatItems: map[string]string{"fmt1": "f1", "fmt2": "f2"}},
				"p2": {ID: "p2", Name: "Profile Two", Cutoff: "WEBDL-1080p", Items: items, FormatItems: map[string]string{"fmt2": "f2"}},
			},
			Formats: map[string]trash.Format{
				"f1": {ID: "f1", Name: "Format One", Specifications: []byte(`[ { "implementation": "SourceSpecification", "fields": {"value":7} } ]`), Scores: map[string]int{"default": 25}},
				"f2": {ID: "f2", Name: "Format Two", Specifications: []byte(`[]`), Scores: map[string]int{"default": 75}},
			},
			Presets: map[string]trash.Preset{"movie": {ID: "sizes", Type: "movie", Qualities: []trash.Quality{{Name: "WEBDL-1080p", Min: 10, Preferred: 20, Max: 30}}}},
		},
	}, KindSelection{
		QualityProfiles:   []SelectedProfile{{TrashID: "p1"}, {TrashID: "p2"}},
		QualityDefinition: &SelectedDefinition{Type: "movie"},
	}
}

func applyMovie(t *testing.T, store *Store, guide *trash.Guide, sel KindSelection) error {
	t.Helper()
	plan, issue := planKind(parser.MediaMovie, guide.Movie, indexKind(guide.Movie), sel)
	if issue != nil || len(plan.skipped) > 0 {
		t.Fatalf("unexpected plan issues: fatal=%+v skipped=%+v", issue, plan.skipped)
	}
	return store.applyKind(t.Context(), parser.MediaMovie, plan)
}

func TestIndexRowsCommitTogetherAndStoreReadsCurrentIndex(t *testing.T) {
	store, pool := openProfiles(t)
	guide, _ := testGuide()
	if err := store.saveGuide(t.Context(), guide.Commit, indexKind(guide.Movie), indexKind(guide.Series)); err != nil {
		t.Fatal(err)
	}
	execTest(t, pool, `ALTER TABLE trash_guide_indexes ADD CHECK (media_kind <> 'series' OR guide_commit <> 'rejected')`)
	if err := store.saveGuide(t.Context(), "rejected", indexKind(guide.Movie), indexKind(guide.Series)); err == nil {
		t.Fatal("expected index write to fail")
	}
	index, err := store.GetGuide(t.Context())
	if err != nil || index.Commit != "before" {
		t.Fatalf("guide after second row was rejected: commit=%q err=%v", index.Commit, err)
	}
	execTest(t, pool, `UPDATE trash_guide_indexes SET entries = 'not JSON' WHERE media_kind = 'movie'`)
	if _, err := store.GetGuide(t.Context()); err == nil || errors.Is(err, ErrGuideUnavailable) {
		t.Fatalf("GetGuide after stored index corruption = %v, want a non-unavailable error", err)
	}
}

func TestResyncWithoutChangesDoesNotWriteRows(t *testing.T) {
	store, pool := openProfiles(t)
	guide, sel := testGuide()
	movie, series := indexKind(guide.Movie), indexKind(guide.Series)
	if err := store.saveGuide(t.Context(), guide.Commit, movie, series); err != nil {
		t.Fatal(err)
	}
	if err := applyMovie(t, store, guide, sel); err != nil {
		t.Fatal(err)
	}
	tables := []string{"quality_profiles", "custom_formats", "quality_profile_scores", "quality_definitions", "trash_guide_indexes"}
	before := make(map[string]string, len(tables))
	for _, table := range tables {
		before[table] = rowHeaders(t, pool, table)
	}
	if err := store.saveGuide(t.Context(), guide.Commit, movie, series); err != nil {
		t.Fatal(err)
	}
	if err := applyMovie(t, store, guide, sel); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if after := rowHeaders(t, pool, table); after != before[table] {
			t.Errorf("unchanged sync modified %s tuple headers: before=%s, after=%s", table, before[table], after)
		}
	}
}

func rowHeaders(t *testing.T, pool *pgxpool.Pool, table string) string {
	t.Helper()
	var headers string
	if err := pool.QueryRow(t.Context(), `SELECT string_agg(concat_ws('/', ctid, xmin, xmax), ',' ORDER BY ctid) FROM `+table).Scan(&headers); err != nil {
		t.Fatal(err)
	}
	return headers
}

func TestApplyRollsBackAllRowsOnLateWriteRefusal(t *testing.T) {
	store, pool := openProfiles(t)
	guide, sel := testGuide()
	if err := applyMovie(t, store, guide, sel); err != nil {
		t.Fatal(err)
	}
	before := dataSnapshot(t, pool)
	execTest(t, pool, `ALTER TABLE quality_definitions ADD CHECK (min_size < 50)`)
	p := guide.Movie.Profiles["p1"]
	p.Name = "Changed"
	delete(p.FormatItems, "fmt1")
	guide.Movie.Profiles["p1"] = p
	sel.QualityProfiles = sel.QualityProfiles[:1]
	sel.QualityDefinition.Qualities = []SizeOverride{{Name: "WEBDL-1080p", Min: pointer(60.0), Preferred: &Limit{Value: 65}, Max: &Limit{Value: 70}}}
	if err := applyMovie(t, store, guide, sel); err == nil {
		t.Fatal("expected size check to reject the apply")
	}
	if after := dataSnapshot(t, pool); after != before {
		t.Fatalf("failed apply modified data: before=%s after=%s", before, after)
	}
}

func TestRenamePreservesProfileAndFormatIDsAndRemovesObsoleteScore(t *testing.T) {
	store, pool := openProfiles(t)
	guide, sel := testGuide()
	if err := applyMovie(t, store, guide, sel); err != nil {
		t.Fatal(err)
	}
	before := ids(t, pool)
	p1, p2 := guide.Movie.Profiles["p1"], guide.Movie.Profiles["p2"]
	p1.Name, p2.Name = p2.Name, p1.Name
	delete(p1.FormatItems, "fmt2") // p2 still uses it; the format stays but this score must go.
	guide.Movie.Profiles["p1"], guide.Movie.Profiles["p2"] = p1, p2
	first, second := guide.Movie.Formats["f1"], guide.Movie.Formats["f2"]
	first.Name, second.Name = second.Name, first.Name
	guide.Movie.Formats["f1"], guide.Movie.Formats["f2"] = first, second
	if err := applyMovie(t, store, guide, sel); err != nil {
		t.Fatal(err)
	}
	if after := ids(t, pool); !reflect.DeepEqual(before, after) {
		t.Fatalf("renames changed IDs: before=%v after=%v", before, after)
	}
	got, err := store.GetQualityProfile(t.Context(), before["p1"])
	if err != nil || got.Name != "Profile Two" || !reflect.DeepEqual(got.Formats, []ScoredFormat{{TrashID: "f1", Name: "Format Two", Score: 25}}) {
		t.Fatalf("renamed profile = %+v, err=%v", got, err)
	}
	var raw string
	if err := pool.QueryRow(t.Context(), `SELECT specifications FROM custom_formats WHERE id = $1`, before["f1"]).Scan(&raw); err != nil || raw != string(first.Specifications) {
		t.Fatalf("stored specifications = %s, err=%v; want original JSON %s", raw, err, first.Specifications)
	}
}

func TestGetQualityProfileDistinguishesUnknownIDFromDatabaseError(t *testing.T) {
	store, pool := openProfiles(t)
	if _, err := store.GetQualityProfile(t.Context(), uuid.Nil); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("unknown profile: %v", err)
	}
	execTest(t, pool, `DROP TABLE quality_profiles CASCADE`)
	if _, err := store.GetQualityProfile(t.Context(), uuid.Nil); err == nil || errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("broken storage: %v, want non-not-found error", err)
	}
}

func dataSnapshot(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var snapshot string
	if err := pool.QueryRow(t.Context(), `SELECT concat(
		(SELECT json_agg(p ORDER BY id) FROM quality_profiles p),
		(SELECT json_agg(f ORDER BY id) FROM custom_formats f),
		(SELECT json_agg(s ORDER BY quality_profile_id, custom_format_id) FROM quality_profile_scores s),
		(SELECT json_agg(q ORDER BY media_kind, quality) FROM quality_definitions q))`).Scan(&snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func ids(t *testing.T, pool *pgxpool.Pool) map[string]uuid.UUID {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT trash_id, id FROM quality_profiles UNION ALL SELECT trash_id, id FROM custom_formats`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	result := map[string]uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		var trashID string
		if err := rows.Scan(&trashID, &id); err != nil {
			t.Fatal(err)
		}
		result[trashID] = id
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}
