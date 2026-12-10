package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

const (
	movieNamingPath  = "radarr/naming/radarr-naming"
	seriesNamingPath = "sonarr/naming/sonarr-naming"
	plexTMDBTemplate = "{Movie CleanTitle} {(Release Year)} {tmdb-{TmdbId}} - {edition-{Edition Tags}} {[MediaInfo 3D]}{[Custom Formats]}{[Quality Full]}{[Mediainfo AudioCodec}{ Mediainfo AudioChannels]}{[MediaInfo VideoDynamicRangeType]}{[Mediainfo VideoCodec]}{-Release Group}"
)

func TestProfileNamingUsesGuideKeysAndRejectsKeysFromOtherSlots(t *testing.T) {
	files := selectionGuideFiles()
	maps.Copy(files, pinnedNamingFiles(t))
	stub := newGuideStub(t, guideArchive(t, "naming", files))
	api, _ := startProfiles(t, dbtest.New(t), stub.download)
	first := waitProfileRun(t, api, time.Time{})
	guide, err := api.GetGuide(t.Context(), &pb.GetGuideRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got := guide.GetMovie().GetNaming()["movie"].GetTemplates()["plex-tmdb"]; got != plexTMDBTemplate {
		t.Fatalf("movie plex-tmdb = %q, want the template from the pinned guide", got)
	}
	if slots := guide.GetSeries().GetNaming(); len(slots) != 4 || slots["episodes.standard"].GetTemplates()["p2p-scene"] == "" || slots["episodes.daily"].GetTemplates()["p2p-scene"] != "" {
		t.Fatalf("incorrect series naming slots: %v", slots)
	}
	if slots := guide.GetMovie().GetNaming(); len(slots) != 1 {
		t.Fatalf("incorrect movie naming slots: %v", slots)
	}
	initial, err := api.GetSyncSettings(t.Context(), &pb.GetSyncSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	seriesDefaults := &pb.SelectedMediaNaming{Season: "default", Episodes: &pb.SelectedEpisodeNaming{Standard: "default", Daily: "default", Anime: "default"}}
	if initial.GetSettings().GetMovie().GetMediaNaming().GetMovie() != "standard" || !proto.Equal(initial.GetSettings().GetSeries().GetMediaNaming(), seriesDefaults) {
		t.Fatalf("unexpected naming defaults: %v", initial)
	}

	selection := movieSelection()
	selection.Movie.MediaNaming = &pb.SelectedMediaNaming{Movie: "plex-tmdb"}
	saveProfileSelection(t, api, selection, first)
	saved, err := api.GetSyncSettings(t.Context(), &pb.GetSyncSettingsRequest{})
	if err != nil || saved.GetSettings().GetMovie().GetMediaNaming().GetMovie() != "plex-tmdb" {
		t.Fatalf("saved movie key = %v, %v", saved, err)
	}
	for _, tc := range []struct {
		slot, key string
		change    func(*pb.ProfileSyncSettings)
	}{
		{"movie", "plex-nope", func(s *pb.ProfileSyncSettings) { s.Movie.MediaNaming.Movie = "plex-nope" }},
		{"episodes.daily", "p2p-scene", func(s *pb.ProfileSyncSettings) { s.Series.MediaNaming.Episodes.Daily = "p2p-scene" }},
	} {
		t.Run(tc.slot, func(t *testing.T) {
			next := proto.CloneOf(saved.GetSettings())
			tc.change(next)
			_, err := api.UpdateSyncSettings(t.Context(), &pb.UpdateSyncSettingsRequest{Settings: next})
			if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), tc.slot) || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("UpdateSyncSettings = %v, want InvalidArgument naming %s and %s", err, tc.slot, tc.key)
			}
			after, err := api.GetSyncSettings(t.Context(), &pb.GetSyncSettingsRequest{})
			if err != nil || !proto.Equal(after, saved) {
				t.Fatalf("invalid selection changed stored settings: %v, %v", after, err)
			}
		})
	}
}

func TestProfileSyncReportsMissingNamingKeyWithoutBlockingProfiles(t *testing.T) {
	files := selectionGuideFiles()
	maps.Copy(files, pinnedNamingFiles(t))
	stub := newGuideStub(t, guideArchive(t, "naming", files))
	db := dbtest.New(t)
	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := core.NewStore(pool)
	if _, err := store.Naming(t.Context()); !errors.Is(err, core.ErrGuideUnavailable) {
		t.Fatalf("Naming before guide download = %v, want ErrGuideUnavailable", err)
	}
	api, app := startProfiles(t, db, stub.download)
	first := waitProfileRun(t, api, time.Time{})
	selection := movieSelection()
	selection.Movie.MediaNaming = &pb.SelectedMediaNaming{Movie: "plex-tmdb"}
	before := saveProfileSelection(t, api, selection, first)
	names, err := store.Naming(t.Context())
	if err != nil || names.Movie != plexTMDBTemplate || names.Season != "Season {season:00}" || names.Standard == "" || names.Daily == "" || names.Anime == "" {
		t.Fatalf("Naming with plex-tmdb and default series = %+v, %v", names, err)
	}

	var radarr map[string]map[string]string
	if err := json.Unmarshal([]byte(files[movieNamingPath]), &radarr); err != nil {
		t.Fatal(err)
	}
	archiveAt := func(commit string) []byte {
		t.Helper()
		data, err := json.Marshal(radarr)
		if err != nil {
			t.Fatal(err)
		}
		files[movieNamingPath] = string(data)
		return guideArchive(t, commit, files)
	}
	delete(radarr["file"], "plex-tmdb")
	const profilePath = "radarr/quality-profiles/one"
	files[profilePath] = strings.Replace(files[profilePath], `"name":"Main"`, `"name":"Renamed"`, 1)
	stub.setBody(archiveAt("missing-key"))
	after := requestProfileSync(t, api, before)
	want := names
	want.Movie = ""
	if got, err := store.Naming(t.Context()); err != nil || got != want {
		t.Fatalf("Naming after a dropped key = %+v, %v; want only movie missing", got, err)
	}
	client := profileClient(app)
	assertProfileIssues(t, client, map[string]string{"movie/skipped/movie": "naming_key_missing"})
	profiles := armadarrv1connect.NewProfileServiceClient(client)
	if got := readProfiles(t, profiles, movieKind); len(got) != 1 || got["Renamed"] == nil {
		t.Fatalf("missing key blocked the profile update: %v", got)
	}

	const revised = "{Movie CleanTitle} {tmdb-{TmdbId}}"
	radarr["file"]["plex-tmdb"] = revised
	stub.setBody(archiveAt("key-restored"))
	requestProfileSync(t, api, after)
	assertProfileIssues(t, client, nil)
	if got, err := store.Naming(t.Context()); err != nil || got.Movie != revised {
		t.Fatalf("Naming after restoring the same key = %+v, %v; want the revised template", got, err)
	}
}

func pinnedNamingFiles(t *testing.T) map[string]string {
	t.Helper()
	file, err := os.Open("testdata/trash-guide.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer gzipReader.Close()
	archive := tar.NewReader(gzipReader)
	files := make(map[string]string)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(strings.TrimPrefix(header.Name, "Guides-master/docs/json/"), ".json")
		if name == movieNamingPath || name == seriesNamingPath {
			data, err := io.ReadAll(archive)
			if err != nil {
				t.Fatal(err)
			}
			files[name] = string(data)
		}
	}
	if len(files) != 2 {
		t.Fatal("pinned guide fixture must contain Radarr and Sonarr naming JSON")
	}
	return files
}
