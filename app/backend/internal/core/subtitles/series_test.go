package subtitles

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func (suite *fixture) seriesFiles(t *testing.T, count int32) (int32, []library.MediaFile) {
	t.Helper()
	ctx := t.Context()
	root, err := suite.catalog.AddRootFolder(ctx, library.MediaSeries, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root.Path, "Show")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	show := suite.insert(t, `INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
 VALUES(600,123,'Show','show','','ja','en','ended','standard',$1,true,$2,now())`, dir, suite.profile)
	suite.exec(t, `INSERT INTO seasons VALUES($1,1,true)`, show)
	var files []library.MediaFile
	for number := int32(1); number <= count; number++ {
		path := filepath.Join(dir, "E0"+decimal(number)+".mkv")
		info := writeFile(t, path, "video")
		id := suite.insert(t, `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,media_info,added_at) VALUES($1,$2,$3,$4,'Unknown',1,'{}',now())`, show, path, info.Size(), info.ModTime())
		suite.exec(t, `INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,media_file_id) VALUES($1,1,$2,$2,'Ep','',$3)`, show, number, id)
		files = append(files, library.MediaFile{ID: id, Path: path})
	}
	return show, files
}

type rowCounter struct{ rows atomic.Int64 }

func (*rowCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (c *rowCounter) TraceQueryEnd(_ context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if data.CommandTag.Select() {
		c.rows.Add(data.CommandTag.RowsAffected())
	}
}

func TestScheduledSearchReadsScaleWithEpisodeCount(t *testing.T) {
	measure := func(count int32) int64 {
		suite := newFixture(t)
		_, files := suite.seriesFiles(t, count)
		for _, file := range files {
			suite.sidecar(t, file, "fr", "", text)
		}
		suite.ageMissingWants(t)
		counter := new(rowCounter)
		config := suite.pool.Config()
		config.ConnConfig.Tracer = counter
		pool, err := pgxpool.NewWithConfig(t.Context(), config)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		service := New(pool, library.New(library.NewStore(pool), library.Dependencies{}), suite.providers, suite.settings, nil, nil)
		if err := service.run(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		suite.count(t, `issues WHERE reason='missing_subtitle' AND params->>'alert'='true'`, int(count))
		return counter.rows.Load()
	}
	// Doubling a season must not reread every sibling for each missing file.
	small, large := measure(12), measure(24)
	t.Logf("rows read for 12 and 24 episodes: %d and %d", small, large)
	if small == 0 || large > 3*small {
		t.Fatalf("rows read for 12 and 24 episodes: %d and %d", small, large)
	}
}

func TestSeriesActionsPreserveDismissedSiblingAndSkipSharedFile(t *testing.T) {
	suite := newFixture(t)
	ctx := t.Context()
	show, files := suite.seriesFiles(t, 3)
	suite.exec(t, `INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,media_file_id) VALUES($1,1,4,4,'Ep','',$2)`, show, files[2].ID)
	_, plain, _ := suite.timedVideo(t, files[1])
	sub := suite.sidecar(t, files[1], "en", "", text)
	suite.providerRow(t, sub)
	replace(t, sub.Path, text, sub.Generation.MTimeNS)
	stub := suite.configure(t)
	suite.runJob(t)
	if _, err := suite.Search(ctx, files[2].ID); err != nil {
		t.Fatal(err)
	}
	if len(stub.queries) != 1 || stub.queries[0].Episode != 1 || stub.queries[0].Interactive {
		t.Fatalf("shared file queried: %+v", stub.queries)
	}
	suite.exec(t, `UPDATE issues SET first_seen_at=now()-interval '73 hours',dismissed_at=now(),notified_at=now()`)
	suite.runJob(t)
	issues := suite.stored(t)
	if len(issues) != 1 || issues[0].Subject != sidecarPath(files[0].Path, Want{Language: "en"}) || issues[0].Params["alert"] != "true" {
		t.Fatalf("first episode: %+v", issues)
	}
	sibling := issues[0]
	result, err := suite.Check(ctx, sub.ID)
	if err != nil || result.Verdict != "invalid" || len(suite.stored(t)) != 2 {
		t.Fatalf("validate: %s, %v", result.Verdict, err)
	}
	suite.count(t, `subtitle_files WHERE origin='external' AND provider IS NULL AND verdict='invalid'`, 1)
	suite.count(t, "subtitle_blocklist", 0)
	stub.candidates = []string{"good"}
	stub.bodies["good"] = plain
	rows, err := suite.Search(ctx, files[1].ID)
	if err != nil || len(rows) != 1 || rows[0].Verdict != "passed" {
		t.Fatalf("published: %+v %v", rows, err)
	}
	query := stub.queries[len(stub.queries)-1]
	if !query.Interactive || query.Season != 1 || query.Episode != 2 || query.TVDBID != 123 || query.TMDBID != 600 {
		t.Fatalf("episode query: %+v", query)
	}
	suite.count(t, `history h JOIN episodes e ON e.id=h.episode_id WHERE e.episode_number=2 AND h.event='subtitle_downloaded' AND h.series_id=e.series_id`, 1)
	issues = suite.stored(t)
	if len(issues) != 1 || issues[0].ID != sibling.ID || !issues[0].FirstSeenAt.Equal(sibling.FirstSeenAt) || issues[0].Params["alert"] != "true" || issues[0].DismissedAt == nil || issues[0].NotifiedAt == nil || !issues[0].DismissedAt.Equal(*sibling.DismissedAt) || !issues[0].NotifiedAt.Equal(*sibling.NotifiedAt) {
		t.Fatalf("changed sibling: %+v", issues)
	}
}
