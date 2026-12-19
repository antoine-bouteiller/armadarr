package subtitles

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func TestOverviewListsCurrentMissingFullWantsWithoutIssues(t *testing.T) {
	suite := newFixture(t)
	if err := suite.catalog.UpdateLanguages(t.Context(), library.Languages{Native: "fr", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	file := suite.movie(t, 601)
	partial := suite.movie(t, 602)
	suite.sidecar(t, partial, "en", "", text)
	suite.movie(t, 603)
	suite.exec(t, `UPDATE movies SET original_language='fr' WHERE tmdb_id=603`)
	embedded := suite.movie(t, 604)
	suite.exec(t, `UPDATE media_files SET media_info='{"tracks":[{"kind":"subtitle","language":"eng"},{"kind":"subtitle","language":"fre","forced":true}]}' WHERE id=$1`, embedded.ID)
	suite.sidecar(t, embedded, "fr", "invalid", text)
	pending := suite.movie(t, 605)
	suite.exec(t, `UPDATE media_files SET transcode_pending=true WHERE id=$1`, pending.ID)
	suite.exec(t, `INSERT INTO series(id,tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at) OVERRIDING SYSTEM VALUE
 VALUES (7,600,123,'Show','show','','ja','en','ended','standard','/tv/Show',true,$1,now())`, suite.profile)
	suite.exec(t, `INSERT INTO seasons VALUES(7,1,true)`)
	expected := []MissingFile{
		{Kind: library.MediaMovie, TMDBID: 601, MediaFileID: file.ID, Title: "Film", Languages: []string{"en", "fr"}},
		{Kind: library.MediaMovie, TMDBID: 602, MediaFileID: partial.ID, Title: "Film", Languages: []string{"fr"}},
		{Kind: library.MediaMovie, TMDBID: 604, MediaFileID: embedded.ID, Title: "Film", Languages: []string{"en", "fr"}},
	}
	for episode := int32(1); episode <= 2; episode++ {
		id := suite.insert(t, `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,media_info,added_at,transcode_pending) VALUES (7,'/tv/Show/'||$1::text||'.mkv',10,now(),'Unknown',1,'{}',now(),false)`, decimal(episode))
		suite.exec(t, `INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at,media_file_id) VALUES(7,1,$1,$1,'Ep','',now(),$2)`, episode, id)
		expected = append(expected, MissingFile{Kind: library.MediaSeries, TMDBID: 600, MediaFileID: id, Title: "Show", Languages: []string{"en", "fr"}, SeasonNumber: 1, EpisodeNumber: episode})
	}
	suite.runJob(t)
	suite.count(t, "issues", 0)
	counter := new(statementCounter)
	config := suite.pool.Config()
	config.ConnConfig.Tracer = counter
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	traced := New(pool, library.New(library.NewStore(pool), library.Dependencies{}), suite.providers, suite.settings, nil, nil)
	got, err := traced.ListMissing(t.Context())
	if err != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("overview = %+v, %v; want %+v", got, err, expected)
	}
	// The languages setting, then one catalog query.
	if statements := counter.statements.Load(); statements != 2 {
		t.Fatalf("statements = %d; want 2", statements)
	}
	suite.sidecar(t, file, "en", "", text)
	expected[0].Languages = []string{"fr"}
	if got, err := suite.ListMissing(t.Context()); err != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("after en sidecar: %+v, %v", got, err)
	}
}

type statementCounter struct{ statements atomic.Int64 }

func (c *statementCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.statements.Add(1)
	return ctx
}

func (*statementCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
