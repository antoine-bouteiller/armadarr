package grabbing

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

const (
	arrivalTitle     = "Arrival.2016.1080p.BluRay.x264-GRP"
	episodePairTitle = "Show.S01E02E03.1080p.BluRay.x264-GRP"
	unparseableTitle = "???"
	pairTorrent      = "d4:infod6:lengthi1e4:name11:episodepair12:piece lengthi16384e6:pieces20:abcdefghijklmnopqrstee"
)

func submissionCatalog(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	submissionSQL(t, pool, `
		INSERT INTO quality_profiles (media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','Movies',true,'[{"name":"Bluray-1080p","allowed":true},{"name":"HDTV-720p","allowed":true}]','Bluray-1080p',0,0,0,'movies'),
		       ('series','Series',true,'[{"name":"Bluray-1080p","allowed":true},{"name":"HDTV-720p","allowed":true}]','Bluray-1080p',0,0,0,'series');
		INSERT INTO movies(tmdb_id,title,clean_title,year,overview,original_language,metadata_language,path,minimum_availability,digital_release_on,quality_profile_id,added_at)
		VALUES (42,'Arrival','arrival',2016,'','en','fr','/movies/Arrival','released','2017-01-01',1,now()),
		       (43,'Alien','alien',1979,'','fr','en','/movies/Alien','released','1980-01-01',1,now());
		INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
		VALUES (50,60,'Show','show','','en','en','continuing','standard','/series/show',true,2,now());
		INSERT INTO seasons VALUES (1,1,true),(1,2,false);
		INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at)
		VALUES (1,1,1,61,'One','','2020-01-01'),(1,1,2,62,'Two','','2020-01-01'),(1,1,3,63,'Three','','2020-01-01'),(1,2,1,64,'Extra','','2020-01-01');
		UPDATE indexers SET enabled=true WHERE id=1;`)
	return pool
}

func submissionSQL(t *testing.T, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func submissionHashRelease(title, digit string) indexers.Release {
	hash := strings.Repeat(digit, 40)
	return indexers.Release{IndexerID: 1, Title: title, InfoHash: hash, Magnet: "magnet:?xt=urn:btih:" + hash}
}

func submissionDomain(t *testing.T, pool *pgxpool.Pool) (*Domain, *listingFixture, *clientFixture) {
	t.Helper()
	submissionSQL(t, pool, `INSERT INTO download_clients(name,kind,settings,enabled,is_default) VALUES ('A','qbittorrent','{"movie_category":"films","series_category":"tv"}',true,true)`)
	tracker := activity.NewStore(pool)
	reconcileSubmission(t, tracker)
	source := new(listingFixture)
	clients := downloadclients.NewStore(pool, nil)
	client, err := clients.Default(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	queue := &clientFixture{client: client, session: fixtureSession}
	return New(pool, source, clients, queue, tracker), source, queue
}

func reconcileSubmission(t *testing.T, tracker *activity.Store) {
	t.Helper()
	if err := tracker.WithClient(t.Context(), 1, func(locked *activity.Locked) error {
		return locked.Reconcile(t.Context(), fixtureSession, "films", "tv", nil, nil)
	}); err != nil {
		t.Fatal(err)
	}
}

func assertEpisodeHistory(t *testing.T, pool *pgxpool.Pool, itemID string, want ...int32) {
	t.Helper()
	var ids []int32
	if err := pool.QueryRow(t.Context(), `SELECT ARRAY(SELECT episode_id FROM history WHERE event='grabbed' AND download_id=$1 ORDER BY episode_id)`, itemID).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("history episodes for %q = %v, want %v", itemID, ids, want)
	}
}

func TestSubmissionRedactsOfferCredentialsBeforePersistence(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, _ := submissionDomain(t, pool)
	source.file = []byte(pairTorrent)
	release := indexers.Release{Title: episodePairTitle + "-PrivateToken", IndexerID: 1, TorrentURL: "https://tracker.test/file?passkey=PrivateToken&auth=Source"}
	id, _, err := domain.SubmitManual(t.Context(), Target{EpisodeID: 2}, release, nil, nil)
	if err != nil || id == "" {
		t.Fatalf("submission: id=%q, err=%v", id, err)
	}
	var title, linkedTitle, indexer string
	err = pool.QueryRow(t.Context(), `SELECT h.source_title, l.source_title, h.data::jsonb->>'indexer_name' FROM history h JOIN activity_links l ON h.download_id=l.item_id WHERE h.download_id=$1`, id).Scan(&title, &linkedTitle, &indexer)
	if err != nil || title != "Redacted release title" || linkedTitle != title || indexer != "Redacted indexer name" {
		t.Fatalf("history/link title not redacted: %v", err)
	}
}

func TestHybridSubmissionChecksV1Alias(t *testing.T) {
	for _, state := range []string{"present", "blocklisted"} {
		t.Run(state, func(t *testing.T) {
			pool := submissionCatalog(t)
			domain, _, queue := submissionDomain(t, pool)
			ctx := t.Context()
			release := submissionHashRelease(arrivalTitle, "a")
			v1Hash := release.InfoHash
			release.InfoHash = ""
			release.Magnet += "&xt=urn:btmh:1220" + strings.Repeat("b", 64)
			if state == "present" {
				if err := domain.tracker.WithClient(ctx, 1, func(locked *activity.Locked) error {
					return locked.Reconcile(ctx, fixtureSession, "films", "tv", []activity.Item{{ID: v1Hash, Category: "other"}}, nil)
				}); err != nil {
					t.Fatal(err)
				}
			} else {
				submissionSQL(t, pool, `INSERT INTO release_blocklist(movie_id,info_hash,source_title,quality,message,blocked_at) VALUES(1,$1,'other','Unknown','removed',now())`, v1Hash)
			}
			id, updated, err := domain.SubmitManual(ctx, Target{MovieID: 1}, release, nil, nil)
			if id != "" || len(queue.adds) != 0 || state == "present" && !errors.Is(err, ErrSubmission) || state == "blocklisted" && (err != nil || updated == nil || !slices.Contains(updated.Reasons, "blocklisted")) {
				t.Fatalf("hybrid submission = %q, %v, %v; adds=%d", id, updated, err, len(queue.adds))
			}
		})
	}
}

func TestRSSChoosesAlternativeToUnmanagedPresentIdentity(t *testing.T) {
	domain, _, queue := submissionDomain(t, submissionCatalog(t))
	ctx := t.Context()
	present := submissionHashRelease(arrivalTitle, "a")
	alternate := submissionHashRelease("Arrival.2016.720p.HDTV.x264-GRP", "b")
	if err := domain.tracker.WithClient(ctx, 1, func(locked *activity.Locked) error {
		return locked.Reconcile(ctx, fixtureSession, "films", "tv", []activity.Item{{ID: present.InfoHash, Category: "manual"}}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	if err := domain.Evaluate(ctx, []indexers.Release{present, alternate}); err != nil || len(queue.adds) != 1 || queue.adds[0].Magnet != alternate.Magnet {
		t.Fatalf("RSS selected %v, err=%v; want alternate", queue.adds, err)
	}
}

func TestSubmissionReturnsFreshWrongMatchBeforeFetching(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, queue := submissionDomain(t, pool)
	release := submissionHashRelease(arrivalTitle, "a")
	source.offers = []indexers.Release{release}
	target := Target{MovieID: 1}
	offers, err := domain.Interactive(t.Context(), target, nil)
	if err != nil || len(offers) != 1 || !offers[0].MatchesTarget {
		t.Fatalf("initial match: %v, %v", offers, err)
	}
	submissionSQL(t, pool, `UPDATE movies SET year=2017 WHERE id=1`)
	itemID, updated, err := domain.SubmitManual(t.Context(), target, release, offers[0].Reasons, nil)
	if err != nil || itemID != "" || updated == nil || updated.MatchesTarget || !slices.Contains(updated.Reasons, "wrong_or_unmatched") || source.fetches != 0 || len(queue.adds) != 0 {
		t.Fatalf("fresh wrong match = %q, %v, %v; fetches=%d, adds=%d", itemID, updated, err, source.fetches, len(queue.adds))
	}
	itemID, _, err = domain.SubmitManual(t.Context(), target, release, updated.Reasons, &activity.Media{MovieID: 1})
	if err != nil || itemID != release.InfoHash || len(queue.adds) != 1 {
		t.Fatalf("explicitly corrected movie = %q, %v; adds=%d", itemID, err, len(queue.adds))
	}
}

func TestSubmissionDistinguishesIdenticalReplayFromOverlap(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, queue := submissionDomain(t, pool)
	ctx := t.Context()
	target := Target{MovieID: 1}
	first := submissionHashRelease(arrivalTitle, "a")
	if id, _, err := domain.SubmitManual(ctx, target, first, nil, nil); err != nil || id != first.InfoHash {
		t.Fatalf("first submission = %q, %v", id, err)
	}
	second := submissionHashRelease(arrivalTitle, "b")
	hashless := second
	hashless.InfoHash = ""
	if id, updated, err := domain.SubmitManual(ctx, target, hashless, nil, nil); err != nil || id != "" || updated == nil || !slices.Contains(updated.Reasons, "reserved") || source.fetches != 1 {
		t.Fatalf("unconfirmed hashless overlap = %q, %v, %v; fetches=%d", id, updated, err, source.fetches)
	}
	if id, updated, err := domain.SubmitManual(ctx, target, hashless, []string{"reserved"}, nil); err != nil || updated != nil || id != second.InfoHash {
		t.Fatalf("confirmed different identity = %q, %v, %v", id, updated, err)
	}
	hashless = first
	hashless.InfoHash = ""
	if id, updated, err := domain.SubmitManual(ctx, target, hashless, []string{"reserved"}, nil); err != nil || updated != nil || id != first.InfoHash || len(queue.adds) != 2 {
		t.Fatalf("resolved identical replay = %q, %v, %v; adds=%d", id, updated, err, len(queue.adds))
	}
	if id, updated, err := domain.SubmitManual(ctx, target, first, nil, nil); err != nil || updated != nil || id != first.InfoHash || source.fetches != 3 {
		t.Fatalf("known identical replay = %q, %v, %v; fetches=%d", id, updated, err, source.fetches)
	}
	// Even a deliberate correction must not silently reassign an active identity.
	_, _, err := domain.SubmitManual(ctx, Target{MovieID: 2}, first, []string{"wrong_or_unmatched"}, &activity.Media{MovieID: 2})
	if !errors.Is(err, ErrSubmission) || len(queue.adds) != 2 {
		t.Fatalf("identity linked elsewhere: %v, adds=%d", err, len(queue.adds))
	}
}

func TestInteractiveWrongRowUsesSearchedProfileAndFiles(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, _ := submissionDomain(t, pool)
	submissionSQL(t, pool, `
		INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','Other',false,'[]','Unknown',0,0,0,'other');
		UPDATE movies SET quality_profile_id=3 WHERE id=2;
		INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
		VALUES (2,'/movies/Alien/Alien.1979.1080p.BluRay.mkv',1,now(),'Bluray-1080p',1,now());
		WITH format AS (
			INSERT INTO custom_formats(media_kind,name,include_in_rename,specifications,trash_id)
			VALUES ('movie','Alien release',false,'[{"implementation":"ReleaseTitleSpecification","fields":{"value":"Alien"}}]','alien-release') RETURNING id
		)
		INSERT INTO quality_profile_scores SELECT 1,id,100 FROM format;`)
	source.offers = []indexers.Release{submissionHashRelease("Alien.1979.1080p.BluRay.x264-GRP", "a")}
	offers, err := domain.Interactive(t.Context(), Target{MovieID: 1}, nil)
	if err != nil || len(offers) != 1 {
		t.Fatalf("interactive: %v, %v", offers, err)
	}
	row := offers[0]
	if row.MatchesTarget || row.Media.MovieID != 2 || !row.Verdict.QualityAllowed || !row.Verdict.Score.Known || row.Verdict.Score.Value != 100 || !slices.Equal(row.Reasons, []string{"wrong_or_unmatched"}) {
		t.Fatalf("wrong row should report the wrong attribution but score against Arrival: %+v", row)
	}
}

func TestInteractiveReportsProfileTimeoutsFromWholeBatch(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, _ := submissionDomain(t, pool)
	submissionSQL(t, pool, `WITH formats AS (
		INSERT INTO custom_formats(media_kind,name,include_in_rename,specifications,trash_id) VALUES
		('movie','secret-first',false,'[{"implementation":"ReleaseTitleSpecification","name":"secret-label","fields":{"value":"^Arrival[.].*-(a|aa)+$"}}]','timeout-a'),
		('movie','secret-second',false,'[{"implementation":"ReleaseTitleSpecification","fields":{"value":"^Arrival[.].*-(c|cc)+$"}}]','timeout-c')
		RETURNING id
	) INSERT INTO quality_profile_scores SELECT 1,id,10 FROM formats;`)
	source.offers = []indexers.Release{
		submissionHashRelease("Arrival.2016.1080p.BluRay.x264-"+strings.Repeat("a", 160)+"!", "a"),
		submissionHashRelease("Arrival.2016.1080p.BluRay.x264-"+strings.Repeat("c", 160)+"!", "b"),
	}
	ctx := t.Context()
	target := Target{MovieID: 1}
	if offers, err := domain.Interactive(ctx, target, nil); err != nil || len(offers) != 2 {
		t.Fatalf("search = %v, %v", offers, err)
	} else if slices.ContainsFunc(offers, func(offer Offer) bool { return len(offer.Verdict.Score.Issues) != 0 }) {
		t.Fatal("offer returned internal pattern diagnostics")
	}
	store := tasks.NewStore(pool)
	issues, err := store.ListIssues(ctx, true)
	if err != nil || len(issues) != 2 {
		t.Fatalf("whole-batch issues = %v, %v", issues, err)
	}
	for _, issue := range issues {
		if issue.Scope != "profile/1" || issue.Reason != "release_pattern_timeout" || len(issue.Params) != 0 || strings.Contains(issue.Subject, "secret") || strings.Contains(issue.Subject, "Arrival") {
			t.Fatalf("unexpected issue: %+v", issue)
		}
	}
	if err := store.DismissIssue(ctx, issues[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := domain.SubmitManual(ctx, target, source.offers[0], nil, nil); err != nil {
		t.Fatal(err)
	}
	source.offers[0], source.offers[1] = source.offers[1], source.offers[0]
	if _, err := domain.Interactive(ctx, target, nil); err != nil {
		t.Fatal(err)
	}
	pending, err := store.ListIssues(ctx, false)
	if err != nil || len(pending) != 1 || pending[0].ID != issues[1].ID {
		t.Fatalf("repeated assessment republished dismissed issue: %v, %v", pending, err)
	}
	source.offers = []indexers.Release{submissionHashRelease(arrivalTitle, "d")}
	if _, err := domain.Interactive(ctx, target, nil); err != nil {
		t.Fatal(err)
	}
	issues, err = store.ListIssues(ctx, true)
	if err != nil || len(issues) != 0 {
		t.Fatalf("clean assessment retained stale issues: %v, %v", issues, err)
	}
}

func TestSubmissionRechecksBothHashlessBlocklistIdentities(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, queue := submissionDomain(t, pool)
	source.file = []byte(pairTorrent)
	release := indexers.Release{IndexerID: 1, Title: episodePairTitle}
	target := Target{EpisodeID: 2}
	const itemHash = "ab3de1b480c7102e3c26b357a9b8e1d8fa6f5e4b"
	ctx := t.Context()
	submissionSQL(t, pool, `INSERT INTO release_blocklist(series_id,indexer_id,source_title,quality,message,blocked_at,title_fingerprint) VALUES(1,1,$1,'Unknown','removed',now(),encode(sha256(convert_to($1,'UTF8')),'hex'))`, release.Title)
	id, refreshed, err := domain.SubmitManual(ctx, target, release, nil, nil)
	if id != "" || err != nil || refreshed == nil || !slices.Equal(refreshed.Reasons, []string{"blocklisted"}) || source.fetches != 0 || len(queue.adds) != 0 {
		t.Fatalf("hashless listing recheck = %q, %v, %v; fetches=%d, adds=%d", id, refreshed, err, source.fetches, len(queue.adds))
	}
	submissionSQL(t, pool, `UPDATE release_blocklist SET indexer_id=2, source_title='another listing', info_hash=$1`, itemHash)
	id, refreshed, err = domain.SubmitManual(ctx, target, release, nil, nil)
	if id != "" || err != nil || refreshed == nil || !slices.Equal(refreshed.Reasons, []string{"blocklisted"}) || source.fetches != 1 || len(queue.adds) != 0 {
		t.Fatalf("resolved hash recheck = %q, %v, %v; fetches=%d, adds=%d", id, refreshed, err, source.fetches, len(queue.adds))
	}
	id, _, err = domain.SubmitManual(ctx, target, release, refreshed.Reasons, nil)
	if id != itemHash || err != nil || len(queue.adds) != 1 {
		t.Fatalf("confirmed after recheck = %q, %v; adds=%d", id, err, len(queue.adds))
	}
}

func TestSubmissionDoesNotRetryAbsentPendingItem(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, queue := submissionDomain(t, pool)
	ctx := t.Context()
	first := submissionHashRelease(arrivalTitle, "a")
	if id, _, err := domain.SubmitManual(ctx, Target{MovieID: 1}, first, nil, nil); err != nil || id != first.InfoHash {
		t.Fatalf("first submission = %q, %v", id, err)
	}
	if err := domain.tracker.WithClient(ctx, 1, func(locked *activity.Locked) error {
		return locked.Reconcile(ctx, fixtureSession, "films", "tv", []activity.Item{{ID: first.InfoHash}}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	domain.tracker = activity.NewStore(pool)
	reconcileSubmission(t, domain.tracker)
	// Exercise fresh submission, not just initial RSS selection, after the first poll of a
	// new process marked the recorded identity pending (rather than merely inactive).
	second := submissionHashRelease(arrivalTitle, "b")
	respelled := first
	respelled.Title = "Alien.1979.1080p.BluRay.x264-GRP"
	for _, test := range []struct {
		release indexers.Release
		movieID int32
	}{
		{first, 1}, {second, 1}, {respelled, 2},
	} {
		id, err := domain.submitAutomatic(ctx, Offer{Release: test.release, Media: activity.Media{MovieID: test.movieID}})
		if id != "" || err != nil || source.fetches != 1 || len(queue.adds) != 1 {
			t.Fatalf("pending coverage was retried: %q, %v; fetches=%d, adds=%d", id, err, source.fetches, len(queue.adds))
		}
	}
	if err := domain.tracker.WithClient(ctx, 1, func(locked *activity.Locked) error {
		return locked.ResolveRemoval(ctx, fixtureSession, first.InfoHash, false)
	}); err != nil {
		t.Fatal(err)
	}
	if err := domain.Evaluate(ctx, []indexers.Release{first}); err != nil || source.fetches != 2 || len(queue.adds) != 2 {
		t.Fatalf("explicitly released coverage was not retried: %v; fetches=%d, adds=%d", err, source.fetches, len(queue.adds))
	}
}

func TestSubmissionReevaluatesEveryCoveredEpisode(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, queue := submissionDomain(t, pool)
	ctx := t.Context()
	release := submissionHashRelease("Show.S01+S02.1080p.BluRay.x264-GRP", "a")
	winners, err := domain.winners(ctx, []indexers.Release{release})
	if err != nil || len(winners) != 1 || !slices.Equal(sortedIDs(winners[0].Media.EpisodeIDs), []int32{1, 2, 3, 4}) {
		t.Fatalf("original pack winner = %v, %v", winners, err)
	}
	submissionSQL(t, pool, `UPDATE episodes SET aired_at=now()+interval '1 day' WHERE id=4`)
	id, err := domain.submitAutomatic(ctx, winners[0])
	if id != "" || err != nil || source.fetches != 0 || len(queue.adds) != 0 {
		t.Fatalf("pack with a newly future unselected episode = %q, %v; fetches=%d, adds=%d", id, err, source.fetches, len(queue.adds))
	}
}

func TestSubmissionRejectsUpcomingMovieAndDailyUpgrade(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, queue := submissionDomain(t, pool)
	ctx := t.Context()
	release := submissionHashRelease(arrivalTitle, "a")
	winners, err := domain.winners(ctx, []indexers.Release{release})
	if err != nil || len(winners) != 1 {
		t.Fatalf("original missing movie winner = %v, %v", winners, err)
	}
	submissionSQL(t, pool, `
		INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
		VALUES (1,'/movies/Arrival/Arrival.2016.720p.HDTV.mkv',1,now(),'HDTV-720p',1,now());
		UPDATE movies SET digital_release_on=current_date + 1 WHERE id=1;`)
	if err := domain.Evaluate(ctx, []indexers.Release{release}); err != nil || source.fetches != 0 {
		t.Fatalf("upcoming movie was eligible for RSS: %v; fetches=%d", err, source.fetches)
	}
	submissionSQL(t, pool, `UPDATE movies SET digital_release_on=current_date - 1 WHERE id=1`)
	winner := winners[0]
	winner.missingOnly = true
	if id, err := domain.submitAutomatic(ctx, winner); id != "" || err != nil || source.fetches != 0 {
		t.Fatalf("daily winner became an upgrade before submission: %q, %v; fetches=%d", id, err, source.fetches)
	}
	if err := domain.Evaluate(ctx, []indexers.Release{release}); err != nil || source.fetches != 1 || len(queue.adds) != 1 {
		t.Fatalf("RSS did not submit eligible upgrade: %v; fetches=%d, adds=%d", err, source.fetches, len(queue.adds))
	}
}

func TestSubmissionDoesNotRefetchBlocklistedHashlessRedactedTitle(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, _ := submissionDomain(t, pool)
	source.file = []byte(pairTorrent)
	ctx := t.Context()
	target := Target{EpisodeID: 2}
	release := indexers.Release{Title: episodePairTitle + "-PrivateToken", IndexerID: 1, TorrentURL: "https://tracker.test/file?passkey=PrivateToken"}
	id, _, err := domain.SubmitManual(ctx, target, release, nil, nil)
	if err != nil || id == "" {
		t.Fatalf("initial submission: id=%q, err=%v", id, err)
	}
	if err := domain.tracker.WithClient(ctx, 1, func(locked *activity.Locked) error { return locked.Removed(ctx, []string{id}) }); err != nil {
		t.Fatal(err)
	}
	id, updated, err := domain.SubmitManual(ctx, target, release, nil, nil)
	if err != nil || id != "" || updated == nil || !slices.Contains(updated.Reasons, "blocklisted") || source.fetches != 1 {
		t.Fatalf("hashless replay: id=%q, reasons=%v, err=%v, fetches=%d", id, updated, err, source.fetches)
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT source_title FROM release_blocklist`).Scan(&stored); err != nil || stored != "Redacted release title" {
		t.Fatalf("blocklist title = %q, %v", stored, err)
	}
}
