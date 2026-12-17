package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

const (
	episodeVideo   = "Show.S01E02.mp4"
	episodeSub     = "Show.S01E02.en.srt"
	episodeItem    = "completed-item"
	episodeSubject = "pack/Show.S01E02.mkv"
	otherSubject   = "duplicate/Show.S01E02.mkv"
)

type episodePublicationFixture struct {
	lib             *Library
	root            RootFolder
	client, oldFile int32
	target          activity.ImportTarget
}

func newEpisodePublicationFixture(t *testing.T) *episodePublicationFixture {
	t.Helper()
	pool := newPool(t)
	lib := New(NewStore(pool), Dependencies{})
	root := scanRootForTest(t, lib, MediaSeries)
	path := filepath.Join(root.Path, "Show")
	series := insertSeries(t, pool, insertProfile(t, pool, "series", "Series"), 1, path)
	exec(t, pool, `INSERT INTO seasons VALUES($1,1,true)`, series)
	exec(t, pool, `INSERT INTO download_clients(name,kind,enabled,settings) VALUES('torrent','qbittorrent',true,'{}')`)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	save := func(name string) (string, fs.FileInfo) {
		t.Helper()
		abs := filepath.Join(path, name)
		if err := os.WriteFile(abs, []byte("old "+name), 0o600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			t.Fatal(err)
		}
		return abs, info
	}
	video, info := save(episodeVideo)
	var fileID int32
	if err := pool.QueryRow(t.Context(), `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,media_info,added_at) VALUES($1,$2,$3,$4,'Unknown',1,'{"container":"old"}',now()) RETURNING id`, series, video, info.Size(), info.ModTime().Truncate(time.Microsecond)).Scan(&fileID); err != nil {
		t.Fatal(err)
	}
	addRefreshEpisode(t, pool, series, 1, 2, 102, &fileID)
	sub, info := save(episodeSub)
	identity := IdentifyFile(info)
	exec(t, pool, `INSERT INTO subtitle_files(media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at,device,inode) VALUES($1,$2,'en',false,false,'external',$3,$4,now(),$5,$6)`, fileID, sub, info.Size(), info.ModTime().Truncate(time.Microsecond), subtitleCatalogBits(identity.Device), subtitleCatalogBits(identity.Inode))
	return loadEpisodePublicationFixture(t, pool)
}

func loadEpisodePublicationFixture(t *testing.T, pool *pgxpool.Pool) *episodePublicationFixture {
	t.Helper()
	fixture := &episodePublicationFixture{lib: New(NewStore(pool), Dependencies{})}
	err := pool.QueryRow(t.Context(), `SELECT r.id,r.path,r.media_kind,c.id,e.series_id,e.id,e.media_file_id FROM root_folders r,download_clients c,episodes e`).Scan(&fixture.root.ID, &fixture.root.Path, &fixture.root.Kind, &fixture.client, &fixture.target.SeriesID, &fixture.target.EpisodeID, &fixture.oldFile)
	if err != nil {
		t.Fatal(err)
	}
	return fixture
}

// Run the same catalog + credit callbacks as an importer under a real observed link's gate.
// Recovery, run separately by the observer, has neither this client session nor its gate.
func (fixture *episodePublicationFixture) publish(t *testing.T, point string, disk publicationDisk, commit func(pgx.Tx, context.Context) error) error {
	t.Helper()
	ctx := t.Context()
	session := uuid.New()
	tracker := activity.NewStore(fixture.lib.store.pool)
	item := activity.Item{ID: episodeItem, Name: "Show.S01E02", Category: "tv"}
	err := tracker.WithClient(ctx, fixture.client, func(locked *activity.Locked) error {
		return locked.Reconcile(ctx, session, "movies", "tv", []activity.Item{item}, func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
			return activity.Identification{Media: activity.Media{SeriesID: fixture.target.SeriesID, EpisodeIDs: []int32{fixture.target.EpisodeID}}}, nil
		})
	})
	if err != nil {
		return err
	}
	links, err := tracker.Links(ctx, fixture.client)
	if err != nil || len(links) != 1 {
		t.Fatalf("attribution = %+v, %v", links, err)
	}
	// Both manifest files match this episode, but only one is being retried.
	if err := tracker.WithClient(ctx, fixture.client, func(locked *activity.Locked) error {
		return locked.ReconcileImportIssues(ctx, session, links[0], []tasks.Issue{
			{Subject: episodeSubject, Reason: activity.ImportTranscodeFailed},
			{Subject: otherSubject, Reason: activity.ImportTranscodeFailed},
		})
	}); err != nil {
		return err
	}
	series, err := fixture.lib.GetSeries(ctx, fixture.target.SeriesID)
	if err != nil {
		return err
	}
	old := series.Seasons[0].Episodes[0].File
	operation, err := fixture.lib.BeginImport(ctx, MediaSeries, series.Path)
	if err != nil {
		return err
	}
	backups, err := operation.ImportBackups(series.Path, old)
	if err != nil {
		return err
	}
	stages := []string{episodeVideo, episodeSub}
	for _, name := range stages {
		if err := operation.Stage().WriteFile(name, []byte("upgraded "+name), 0o600); err != nil {
			return err
		}
		if point == "staging" {
			killPublisher(t)
		}
	}
	release := ImportRelease{SeriesID: series.ID, EpisodeID: fixture.target.EpisodeID, RetireID: old.ID, TitlePath: series.Path, Stages: stages, File: MediaFile{Path: old.Path, Quality: "Unknown", QualityRevision: 2, Snapshot: &ffprobe.Snapshot{Container: "mp4"}, Subtitles: []SubtitleFile{{Path: old.Subtitles[0].Path, Language: "en", Origin: "extracted"}}}}
	return tracker.WithClient(ctx, fixture.client, func(locked *activity.Locked) error {
		return operation.finish(ctx, func() (PublicationPlan, error) {
			credited, err := locked.ImportCredited(ctx, session, links[0], fixture.target)
			if err != nil {
				return PublicationPlan{}, err
			}
			if credited {
				return PublicationPlan{}, activity.ErrImportCredited
			}
			return operation.PlanImport(&release, backups)
		}, func(txn pgx.Tx) error {
			if err := operation.WriteImport(ctx, txn, &release); err != nil {
				return err
			}
			if err := locked.RecordImport(ctx, txn, session, links[0], episodeSubject, fixture.target); err != nil {
				return err
			}
			if point == "rollback" {
				return errors.New("reject catalog transaction after recording credit")
			}
			return nil
		}, disk, commit)
	})
}

func (fixture *episodePublicationFixture) assertRelease(t *testing.T, upgraded bool) {
	t.Helper()
	ctx := t.Context()
	prefix, origin, container := "old ", "external", "old"
	wantCredits := 0
	if upgraded {
		prefix, origin, container = "upgraded ", "extracted", "mp4"
		wantCredits = 1
	}
	for _, name := range []string{episodeVideo, episodeSub} {
		data, err := fs.ReadFile(os.DirFS(fixture.root.Path), "Show/"+name)
		if err != nil || string(data) != prefix+name {
			t.Fatalf("%s = %q, %v", name, data, err)
		}
	}
	series, err := fixture.lib.GetSeries(ctx, fixture.target.SeriesID)
	if err != nil {
		t.Fatal(err)
	}
	episode := series.Seasons[0].Episodes[0]
	file := episode.File
	if episode.ID != fixture.target.EpisodeID || file == nil || (file.ID != fixture.oldFile) != upgraded || file.Path != filepath.Join(series.Path, episodeVideo) || file.SizeBytes != int64(len(prefix+episodeVideo)) || file.Snapshot == nil || file.Snapshot.Container != container || len(file.Subtitles) != 1 {
		t.Fatalf("recovered episode = %+v, file = %+v", episode, file)
	}
	sub := file.Subtitles[0]
	if sub.Path != filepath.Join(series.Path, episodeSub) || sub.Origin != origin || sub.SizeBytes != int64(len(prefix+episodeSub)) {
		t.Fatalf("recovered sidecar = %+v", sub)
	}
	var total, target int
	err = fixture.lib.store.pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE h.episode_id=$1 AND h.series_id=l.series_id AND h.download_id=l.item_id AND h.occurred_at>=l.linked_at AND h.source_title=l.source_title AND h.data::jsonb->>'client_id'=l.client_id::text) FROM history h LEFT JOIN activity_links l ON l.client_id=$2 AND l.item_id=$3 WHERE h.event='imported'`, fixture.target.EpisodeID, fixture.client, episodeItem).Scan(&total, &target)
	if err != nil || total != wantCredits || target != wantCredits {
		t.Fatalf("total/attributed episode credit = %d/%d, want %d: %v", total, target, wantCredits, err)
	}
	wantSubjects := []string{otherSubject}
	if !upgraded {
		wantSubjects = append(wantSubjects, episodeSubject)
	}
	var subjects []string
	err = fixture.lib.store.pool.QueryRow(ctx, `SELECT ARRAY(SELECT subject FROM issues WHERE source='downloads.import' AND scope=$1 ORDER BY subject)`, fmt.Sprintf("%d/%s", fixture.client, episodeItem)).Scan(&subjects)
	if err != nil || !slices.Equal(subjects, wantSubjects) {
		t.Fatalf("remaining import issue subjects = %v, want %v: %v", subjects, wantSubjects, err)
	}
	assertJournalCount(t, fixture.lib, 0)
}
