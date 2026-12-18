package activity

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

var testSession = uuid.New()

func TestMain(m *testing.M) { dbtest.Main(m) }

type fixture struct {
	*Store
	pool *pgxpool.Pool
}

func setup(t *testing.T) fixture {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	_, err = pool.Exec(t.Context(), `INSERT INTO download_clients(name,kind,enabled,settings) VALUES ('One','qbittorrent',false,'{}'),('Two','qbittorrent',false,'{}');
 INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id) VALUES ('movie','Test',true,'[]','DVD',0,0,0,'test'),('series','Test',true,'[]','DVD',0,0,0,'test');
 INSERT INTO movies(tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at) SELECT n,'Movie','movie','','en','en','/movies/'||n,'released',1,now() FROM generate_series(1,2) n;
 INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at) VALUES(3,3,'Show','show','','en','en','continuing','standard','/tv/show',true,2,now());
 INSERT INTO seasons VALUES(1,1,true);
 INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview) SELECT 1,1,n,n,'Episode','' FROM generate_series(1,4) n;`)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{NewStore(pool), pool}
}

func (test fixture) lock(t *testing.T, id int32, action func(*Locked)) {
	t.Helper()
	if err := test.WithClient(t.Context(), id, func(locked *Locked) error { action(locked); return nil }); err != nil {
		t.Fatal(err)
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (test fixture) count(t *testing.T, sql string, want int) {
	t.Helper()
	var got int
	check(t, test.pool.QueryRow(t.Context(), sql).Scan(&got))
	if got != want {
		t.Fatalf("%s: got %d, want %d", sql, got, want)
	}
}

func TestAcceptedPackRecordsOnlyItsExactCoverage(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		score := int64(1250)
		grab := Grab{Media: Media{SeriesID: 1, EpisodeIDs: []int32{3, 2}}, ClientID: 1, ItemID: "client:opaque-ID", InfoHash: "abcd", SourceTitle: "Show.S01E02E03", ClientName: "One", IndexerID: 1, IndexerName: "Knaben", Quality: "Bluray-1080p", Origin: "manual", SizeBytes: 4200000000, Score: &score}
		check(t, locked.Accepted(ctx, grab))
		test.count(t, `SELECT count(*) FROM history`, 2)
		test.count(t, `SELECT count(distinct episode_id) FROM history WHERE series_id=1 AND episode_id IN (2,3) AND event='grabbed' AND download_id='client:opaque-ID' AND source_title='Show.S01E02E03' AND data::jsonb @> '{"client_id":1,"client_name":"One","indexer_id":1,"indexer_name":"Knaben","quality":"Bluray-1080p","origin":"manual","size_bytes":4200000000,"score":1250}'`, 2)
		got, err := test.Reservations(ctx)
		check(t, err)
		if len(got) != 1 || !slices.Equal(got[0].EpisodeIDs, []int32{2, 3}) || !locked.Present(grab.ItemID) {
			t.Fatalf("accepted coverage/presence: %+v", got)
		}
		grab.Media = Media{MovieID: 1}
		if locked.Accepted(ctx, grab) == nil {
			t.Fatal("reassigned an existing download")
		}
		test.count(t, `SELECT count(*) FROM history`, 2)
	})
}

func TestAcceptedButUnrecordedAddNeedsNewPollWithoutPartialHistory(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		_, err := test.pool.Exec(ctx, `ALTER TABLE history ADD CHECK (episode_id <> 3)`)
		check(t, err)
		grab := release(0, 1, "pack")
		grab.Media = Media{SeriesID: 1, EpisodeIDs: []int32{2, 3}}
		if err := locked.Accepted(ctx, grab); err == nil || locked.Ready(testSession) {
			t.Fatal("recording failure must require another poll")
		}
		links, err := test.Reservations(ctx)
		check(t, err)
		if len(links) != 0 {
			t.Fatalf("uncommitted coverage = %+v", links)
		}
		test.count(t, `SELECT count(*) FROM history`, 0)
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{{ID: grab.ItemID, Category: "other"}}, nil))
		if !locked.Present(grab.ItemID) {
			t.Fatal("fresh poll missed unowned torrent")
		}
		test.count(t, `SELECT count(*) FROM history`, 0)
	})
}
