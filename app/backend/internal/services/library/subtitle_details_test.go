package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

type subtitleDetailFixture struct {
	api      *Service
	now      time.Time
	insertID func(string, ...any) int32
	exec     func(string, ...any)
}

func startSubtitleDetails(t *testing.T) subtitleDetailFixture {
	t.Helper()
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	catalog := core.New(core.NewStore(pool), core.Dependencies{Now: clock})
	if err := catalog.UpdateLanguages(ctx, core.Languages{Native: "fr", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	api := New(catalog, grabbing.New(pool, nil, nil, nil, nil))
	api.now = clock
	return subtitleDetailFixture{
		api: api,
		now: now,
		insertID: func(query string, args ...any) int32 {
			t.Helper()
			var id int32
			if err := pool.QueryRow(ctx, query, args...).Scan(&id); err != nil {
				t.Fatal(err)
			}
			return id
		},
		exec: func(query string, args ...any) {
			t.Helper()
			if _, err := pool.Exec(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		},
	}
}

func (fixture subtitleDetailFixture) profile(kind string) int32 {
	return fixture.insertID(`INSERT INTO quality_profiles
		(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ($1,'Profile',false,'[]','',0,0,0,'profile') RETURNING id`, kind)
}

func (fixture subtitleDetailFixture) movie(override *string, addedAt time.Time, snapshot string) (movie, file int32) {
	movie = fixture.insertID(`INSERT INTO movies
		(tmdb_id,title,clean_title,overview,original_language,original_language_override,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		VALUES (1,'Movie','movie','','ja',$1,'en','/movies/Movie','released',$2,$3) RETURNING id`,
		override, fixture.profile("movie"), fixture.now.AddDate(-1, 0, 0))
	file = fixture.insertID(`INSERT INTO media_files (movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at,media_info,transcode_pending)
		VALUES ($1,'/movies/Movie/Movie.mkv',1,$2,'WEBDL-1080p',1,$3,$4,false) RETURNING id`, movie, fixture.now, addedAt, snapshot)
	return movie, file
}

func TestGetMovieComputesMissingSubtitleWants(t *testing.T) {
	const week = 7 * 24 * time.Hour
	for _, tc := range []struct {
		name     string
		override *string
		age      time.Duration
		snapshot string
		verdict  string
		pending  bool
		want     []string
	}{
		{name: "native before cutoff", override: new("fr"), age: week - time.Second, snapshot: `{}`, want: []string{"fr forced"}},
		{name: "native at cutoff", override: new("fr"), age: week, snapshot: `{}`},
		{name: "embedded full", snapshot: `{"tracks":[{"kind":"subtitle","language":"eng"}]}`, want: []string{"en", "fr"}},
		{name: "pending transcoding", snapshot: `{}`, pending: true},
		{name: "invalid sidecar", snapshot: `{}`, verdict: "invalid", want: []string{"en", "fr"}},
		{name: "inconclusive sidecar", snapshot: `{}`, verdict: "inconclusive", want: []string{"fr"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := startSubtitleDetails(t)
			movie, file := fixture.movie(tc.override, fixture.now.Add(-tc.age), tc.snapshot)
			if tc.pending {
				fixture.exec(`UPDATE media_files SET transcode_pending=true WHERE id=$1`, file)
			}
			if tc.verdict != "" {
				fixture.exec(`INSERT INTO subtitle_files (media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at,verdict)
					VALUES ($1,'/movies/Movie/Movie.en.srt','en',false,false,'external',1,$2,$2,$3)`, file, fixture.now, tc.verdict)
			}
			result, err := fixture.api.GetMovie(t.Context(), &pb.GetMovieRequest{Id: movie})
			if err != nil {
				t.Fatal(err)
			}
			card := result.GetMovie().GetFile()
			if card.GetId() != file || card.GetTranscodePending() != tc.pending {
				t.Fatalf("movie card = %v, want file %d", card, file)
			}
			var wants []string
			for _, want := range card.GetMissingSubtitles() {
				if want.GetForced() {
					wants = append(wants, want.GetLanguage()+" forced")
				} else {
					wants = append(wants, want.GetLanguage())
				}
			}
			if !slices.Equal(wants, tc.want) {
				t.Fatalf("missing wants = %v, want %v", wants, tc.want)
			}
		})
	}
}

func TestGetSeriesListsMissingWantsOnlyForSinglyLinkedFiles(t *testing.T) {
	fixture := startSubtitleDetails(t)
	series := fixture.insertID(`INSERT INTO series
		(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
		VALUES (600,100,'Series','series','','ja','en','continuing','standard','/series/Series',true,$1,$2) RETURNING id`,
		fixture.profile("series"), fixture.now)
	fixture.exec(`INSERT INTO seasons (series_id,season_number,selected) VALUES ($1,1,true),($1,2,false)`, series)
	addFile := func(path string) int32 {
		return fixture.insertID(`INSERT INTO media_files (series_id,path,size_bytes,modified_at,quality,quality_revision,added_at,media_info,transcode_pending)
			VALUES ($1,$2,1,$3,'WEBDL-1080p',1,$3,'{}',false) RETURNING id`, series, path, fixture.now)
	}
	shared := addFile("/series/Series/shared.mkv")
	single := addFile("/series/Series/single.mkv")
	fixture.exec(`INSERT INTO episodes (series_id,season_number,episode_number,tvdb_id,title,overview,media_file_id)
		VALUES ($1,1,1,101,'','',$2),($1,1,2,102,'','',$3),($1,2,1,201,'','',$2)`, series, shared, single)

	result, err := fixture.api.GetSeries(t.Context(), &pb.GetSeriesRequest{Id: series})
	if err != nil {
		t.Fatal(err)
	}
	cards := result.GetSeries().GetFiles()
	if len(cards) != 2 || cards[0].GetId() != shared || cards[1].GetId() != single {
		t.Fatalf("series cards = %v, want files %d and %d", cards, shared, single)
	}
	if wants := cards[0].GetMissingSubtitles(); len(wants) != 0 {
		t.Errorf("shared file missing wants = %v, want none", wants)
	}
	if wants := cards[1].GetMissingSubtitles(); len(wants) != 2 || wants[0].GetLanguage() != "en" || wants[1].GetLanguage() != "fr" || wants[0].GetForced() || wants[1].GetForced() {
		t.Errorf("singly linked file missing wants = %v, want full English and French", wants)
	}
}

func TestGetMovieReturnsOnlyCatalogMatchedSubtitleGeneration(t *testing.T) {
	fixture := startSubtitleDetails(t)
	movie, file := fixture.movie(nil, fixture.now, `{}`)
	path := filepath.Join(t.TempDir(), "Movie.en.srt")
	if err := os.WriteFile(path, []byte("subtitle"), 0o600); err != nil {
		t.Fatal(err)
	}
	mtime := fixture.now.Add(123456789 * time.Nanosecond)
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	observed := core.IdentifyFile(info)
	id := fixture.insertID(`INSERT INTO subtitle_files (media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at,verdict)
		VALUES ($1,$2,'en',false,false,'external',$3,$4,$5,'inconclusive') RETURNING id`,
		file, path, info.Size(), info.ModTime().Truncate(time.Microsecond), fixture.now)
	read := func() *pb.SubtitleGeneration {
		t.Helper()
		result, err := fixture.api.GetMovie(t.Context(), &pb.GetMovieRequest{Id: movie})
		if err != nil {
			t.Fatal(err)
		}
		rows := result.GetMovie().GetFile().GetSubtitleFiles()
		if len(rows) != 1 || rows[0].GetId() != id || rows[0].GetVerdict() != "inconclusive" {
			t.Fatalf("subtitle cards = %v, want sidecar %d with inconclusive verdict", rows, id)
		}
		return rows[0].GetGeneration()
	}
	if got := read(); got != nil {
		t.Errorf("unobserved sidecar got generation %v", got)
	}
	fixture.exec(`UPDATE subtitle_files SET device=$2, inode=$3 WHERE id=$1`,
		id, int64(observed.Device), int64(observed.Inode)) //nolint:gosec // preserve unsigned stat bits in PostgreSQL bigint
	if got := read(); got == nil || got.GetDevice() != observed.Device || got.GetInode() != observed.Inode ||
		got.GetSizeBytes() != observed.SizeBytes || got.GetMtimeNs() != observed.MTimeNS {
		t.Errorf("matching sidecar generation = %v, want full stat %+v", got, observed)
	}
	fixture.exec(`UPDATE subtitle_files SET device = device # 1 WHERE id=$1`, id)
	if got := read(); got != nil {
		t.Errorf("mismatched sidecar got generation %v", got)
	}
}
