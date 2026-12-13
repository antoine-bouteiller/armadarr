package notifications

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestNotifierGroupsSeriesHistoryByEventAndClient(t *testing.T) {
	pool := newPool(t)
	_, err := pool.Exec(t.Context(), `
INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
VALUES ('series','Test',true,'[]','DVD',0,0,0,'test');
INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,year,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
VALUES (1,1,'Show','show',2024,'','en','en','continuing','standard','/tv/show',true,1,now());
INSERT INTO seasons VALUES (1,1,true), (1,2,true);
INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview)
VALUES (1,1,1,1,'Episode',''), (1,1,2,2,'Episode',''), (1,1,3,3,'Episode',''), (1,1,4,4,'Episode',''), (1,2,1,5,'Episode','');`)
	must(t, err)

	synctest.Test(t, func(t *testing.T) {
		chat := new(chat)
		defer start(t, pool, chat.client())()
		_, err := pool.Exec(t.Context(), `
INSERT INTO history(occurred_at,event,series_id,episode_id,source_title,download_id,data)
SELECT now() - n * interval '1 second', event::history_event, 1, episode_id, source_title, download_id,
       CASE WHEN event = 'imported' THEN json_build_object('client_id',client_id)
            ELSE json_build_object('client_id',client_id,'client_name',client_name,
                                   'indexer_name','Knaben','quality','Bluray-1080p','origin','manual') END::text
FROM (VALUES (1,'grabbed',3,'Show.S01E02E03','pack',1,'One'),
             (2,'grabbed',2,'Show.S01E02','pack',2,'Two'),
             (3,'grabbed',2,'Show.S01E02E03','pack',1,'One'),
             (4,'imported',2,'Show.S01E02E03','pack',1,'One'),
             (5,'imported',3,'Show.S01E02E03','pack',1,'One'),
             (6,'grabbed',5,'Show.Mixed.Pack','mixed',1,'One'),
             (7,'grabbed',1,'Show.Mixed.Pack','mixed',1,'One'),
             (8,'grabbed',4,'Show.Mixed.Pack','mixed',1,'One'),
             (9,'grabbed',2,'Show.Mixed.Pack','mixed',1,'One'),
             (10,'grabbed',2,'Show.Mixed.Pack','mixed',1,'One'),
             (11,'file_deleted',1,'Show.S01E01','deleted',1,'One'))
    AS events(n,event,episode_id,source_title,download_id,client_id,client_name)
ORDER BY n`)
		must(t, err)
		advance(30 * time.Second)

		want := []string{
			"⬇️ Grabbed Show (2024) S01E02–E03\nShow.S01E02E03\nBluray-1080p · Knaben → One · manual",
			"⬇️ Grabbed Show (2024) S01E02\nShow.S01E02\nBluray-1080p · Knaben → Two · manual",
			"✅ Imported Show (2024) S01E02–E03\nShow.S01E02E03",
			"⬇️ Grabbed Show (2024) S01E01–E02, S01E04, S02E01\nShow.Mixed.Pack\nBluray-1080p · Knaben → One · manual",
		}
		if got := chat.texts(); !slices.Equal(got, want) {
			t.Fatalf("messages = %q, want %q", got, want)
		}
		advance(30 * time.Second)
		if got := len(chat.texts()); got != len(want) {
			t.Errorf("sent %d messages after another poll, want %d", got, len(want))
		}
	})
}

func TestHistoryMarkLeavesRowsCommittedAfterReadPending(t *testing.T) {
	pool := newPool(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `
INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
VALUES ('movie','Test',true,'[]','DVD',0,0,0,'test');
INSERT INTO movies(tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
VALUES (1,'Movie','movie','','en','en','/movies/movie','released',1,now());`)
	must(t, err)

	const insert = `INSERT INTO history(occurred_at,event,movie_id,source_title,download_id,data)
VALUES (now(),'imported',1,$1,'shared','{"client_id":1}')`
	// The first row gets the lower id, but is not committed when the store reads the group.
	transaction, err := pool.Begin(ctx)
	must(t, err)
	defer func() { _ = transaction.Rollback(ctx) }()
	_, err = transaction.Exec(ctx, insert, "Movie.Late")
	must(t, err)
	_, err = pool.Exec(ctx, insert, "Movie.Read")
	must(t, err)

	store := newStore(pool)
	groups, err := store.pending(ctx)
	must(t, err)
	if len(groups) != 1 || groups[0].message() != "✅ Imported Movie\nMovie.Read" {
		t.Fatalf("first read should contain only Movie.Read; got %+v", groups)
	}
	must(t, transaction.Commit(ctx))
	must(t, store.MarkHistoryNotified(ctx, groups[0].ids))

	groups, err = store.pending(ctx)
	must(t, err)
	if len(groups) != 1 || groups[0].message() != "✅ Imported Movie\nMovie.Late" {
		t.Fatalf("after marking the first read, only Movie.Late should remain; got %+v", groups)
	}
}
