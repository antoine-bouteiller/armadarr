package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

const libraryMovieKind = pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_MOVIE

func TestLibraryRootRPCRejectsRelativeMissingAndOverlappingPaths(t *testing.T) {
	app := start(t, dbtest.New(t))
	waitHealthy(t, app.health, app.done)
	api := armadarrv1connect.NewLibrarySettingsServiceClient(profileClient(app))
	root := t.TempDir()
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	res, err := api.AddRootFolder(t.Context(), &pb.AddRootFolderRequest{MediaKind: libraryMovieKind, Path: root})
	if err != nil || res.GetRootFolder().GetId() == 0 {
		t.Fatalf("AddRootFolder returned %v, %v", res, err)
	}
	for _, invalid := range []string{"relative", filepath.Join(t.TempDir(), "missing"), nested} {
		if _, err := api.AddRootFolder(t.Context(), &pb.AddRootFolderRequest{MediaKind: libraryMovieKind, Path: invalid}); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("AddRootFolder(%q) = %v, want InvalidArgument", invalid, err)
		}
	}
}

func TestLibraryLanguagesRPCValidatesAndStoresTheSetting(t *testing.T) {
	app := start(t, dbtest.New(t))
	waitHealthy(t, app.health, app.done)
	api := armadarrv1connect.NewLibrarySettingsServiceClient(profileClient(app))
	res, err := api.GetLanguages(t.Context(), &pb.GetLanguagesRequest{})
	if err != nil || res.GetLanguages().GetNative() != "en" || res.GetLanguages().GetForeign() != "en" || !slices.Contains(res.GetOffered(), "fr") {
		t.Fatalf("GetLanguages on an empty database = %v, %v", res, err)
	}
	if _, err := api.UpdateLanguages(t.Context(), &pb.UpdateLanguagesRequest{Languages: &pb.TitleLanguages{Native: "sv", Foreign: "en"}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("UpdateLanguages(sv) = %v, want InvalidArgument", err)
	}
	if _, err := api.UpdateLanguages(t.Context(), &pb.UpdateLanguagesRequest{Languages: &pb.TitleLanguages{Native: "fr", Foreign: "en"}}); err != nil {
		t.Fatal(err)
	}
	res, err = api.GetLanguages(t.Context(), &pb.GetLanguagesRequest{})
	if err != nil || res.GetLanguages().GetNative() != "fr" || res.GetLanguages().GetForeign() != "en" {
		t.Fatalf("GetLanguages after saving French = %v, %v", res, err)
	}
}

func TestLibraryMediaManagementRPCDefaultsValidatesAndStoresTheSetting(t *testing.T) {
	app := start(t, dbtest.New(t))
	waitHealthy(t, app.health, app.done)
	api := armadarrv1connect.NewLibrarySettingsServiceClient(profileClient(app))
	res, err := api.GetMediaManagement(t.Context(), &pb.GetMediaManagementRequest{})
	if err != nil || res.GetMediaManagement().GetImportMode() != "hardlink" {
		t.Fatalf("GetMediaManagement on an empty database = %v, %v", res, err)
	}
	if _, err := api.UpdateMediaManagement(t.Context(), &pb.UpdateMediaManagementRequest{MediaManagement: &pb.MediaManagement{ImportMode: "symlink"}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("UpdateMediaManagement(symlink) = %v, want InvalidArgument", err)
	}
	if _, err := api.UpdateMediaManagement(t.Context(), &pb.UpdateMediaManagementRequest{MediaManagement: &pb.MediaManagement{ImportMode: "copy"}}); err != nil {
		t.Fatal(err)
	}
	res, err = api.GetMediaManagement(t.Context(), &pb.GetMediaManagementRequest{})
	if err != nil || res.GetMediaManagement().GetImportMode() != "copy" {
		t.Fatalf("GetMediaManagement after saving copy = %v, %v", res, err)
	}
}

func TestLibraryRPCLeavesProfileUnconfiguredWhenRootDefaultChanges(t *testing.T) {
	db := dbtest.New(t)
	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	profile := func(name string) int32 {
		t.Helper()
		var id int32
		if err := pool.QueryRow(t.Context(), `INSERT INTO quality_profiles
			(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
			VALUES ('movie',$1,true,'[]','',0,0,0,$1) RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	zulu := profile("Zulu")
	app := start(t, db)
	waitHealthy(t, app.health, app.done)
	api := armadarrv1connect.NewLibrarySettingsServiceClient(profileClient(app))
	root, err := api.AddRootFolder(t.Context(), &pb.AddRootFolderRequest{MediaKind: libraryMovieKind, Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	before, err := api.GetAddDefaults(t.Context(), &pb.GetAddDefaultsRequest{})
	if err != nil || before.GetConfigured() == nil || before.GetDefaults().GetMovie().GetQualityProfileId() != zulu || before.GetConfigured().GetMovie().GetQualityProfileId() != 0 {
		t.Fatalf("GetAddDefaults returned %v, %v; want configured and effective settings with different profile IDs", before, err)
	}
	before.Configured.Movie.RootFolderId = root.GetRootFolder().GetId()
	if _, err := api.UpdateAddDefaults(t.Context(), &pb.UpdateAddDefaultsRequest{Defaults: before.Configured}); err != nil {
		t.Fatal(err)
	}
	alpha := profile("Alpha")
	after, err := api.GetAddDefaults(t.Context(), &pb.GetAddDefaultsRequest{})
	if err != nil || after.GetConfigured().GetMovie().GetRootFolderId() != root.GetRootFolder().GetId() || after.GetConfigured().GetMovie().GetQualityProfileId() != 0 ||
		after.GetDefaults().GetMovie().GetQualityProfileId() != alpha {
		t.Fatalf("editing the root pinned a profile fallback: %v, %v", after, err)
	}
}

func TestLibraryRPCReadsScanSnapshotsAndSharesTheMissingFolderIssue(t *testing.T) {
	probeLog := filepath.Join(t.TempDir(), "probe.log")
	t.Setenv("ARMADARR_TEST_PROBE_LOG", probeLog)
	useLibraryProbe(t)
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/movie/") {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, `{"title":"Life of Pi","release_date":"2012-11-21","original_language":"hi","release_dates":{"results":[{"release_dates":[{"release_date":"2013-02-12T00:00:00Z","type":4}]}]}}`)
	}))
	defer tmdb.Close()
	root := t.TempDir()
	name := "Life of Pi (2012) {tmdb-87827}"
	titlePath := filepath.Join(root, name)
	// The mount guard treats an empty registered root as unavailable.
	for _, path := range []string{titlePath, filepath.Join(root, "Unmatched")} {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, suffix := range []string{".mkv", ".fr.forced.srt", ".en.sdh.srt"} {
		writeLibraryFixture(t, filepath.Join(titlePath, name+suffix))
	}

	guide := newGuideStub(t, guideArchive(t, "library", selectionGuideFiles()))
	db := dbtest.New(t)
	app := startWithEnv(t, db, guide.download, map[string]string{"TMDB_API_URL": tmdb.URL})
	waitHealthy(t, app.health, app.done)
	client := profileClient(app)
	profileSync := armadarrv1connect.NewProfileSyncServiceClient(client)
	initial := waitProfileRun(t, profileSync, time.Time{})
	saveProfileSelection(t, profileSync, movieSelection(), initial)
	tasks := armadarrv1connect.NewTaskServiceClient(client)
	settings := armadarrv1connect.NewLibrarySettingsServiceClient(client)
	library := armadarrv1connect.NewLibraryServiceClient(client)
	issues := armadarrv1connect.NewIssueServiceClient(client)
	previous := waitForLibraryTask(t, app.done, tasks, "library.scan", time.Time{})
	if _, err := settings.AddRootFolder(t.Context(), &pb.AddRootFolderRequest{MediaKind: libraryMovieKind, Path: root}); err != nil {
		t.Fatal(err)
	}
	previous = waitForLibraryTask(t, app.done, tasks, "library.scan", previous)
	listed, err := library.ListMovies(t.Context(), &pb.ListMoviesRequest{})
	if err != nil || len(listed.GetMovies()) != 1 || listed.GetMovies()[0].GetMissing() {
		t.Fatalf("ListMovies after scan returned %v, %v", listed, err)
	}
	lookup := &pb.GetMovieRequest{Id: listed.GetMovies()[0].GetId()}
	for range 2 {
		movie, err := library.GetMovie(t.Context(), lookup)
		if err != nil {
			t.Fatal(err)
		}
		file := movie.GetMovie().GetFile()
		tracks := file.GetMediaInfo().GetTracks()
		if file.GetMediaInfo().GetContainer() != "matroska,webm" || len(tracks) != 3 || tracks[0].GetCodec() != "hevc" ||
			tracks[1].GetLanguage() != "jpn" || !tracks[2].GetForced() {
			t.Fatalf("GetMovie returned unexpected tracks: %v", file)
		}
		subs := file.GetSubtitleFiles()
		if len(subs) != 2 || subs[0].GetLanguage() != "en" || !subs[0].GetHearingImpaired() ||
			subs[1].GetLanguage() != "fr" || !subs[1].GetForced() || subs[1].GetOrigin() != "external" {
			t.Fatalf("GetMovie returned unexpected sidecars: %v", subs)
		}
	}
	previous = runLibraryTask(t, app.done, tasks, "library.scan", previous)
	calls, err := os.ReadFile(probeLog) //nolint:gosec // the fixture's log in a temporary directory
	if err != nil || string(calls) != "probe\n" {
		t.Fatalf("probe calls = %q, %v; GetMovie and an unchanged rescan should not probe again", calls, err)
	}
	t.Run("missing subtitle is tracked without a provider", func(t *testing.T) {
		ctx := t.Context()
		subtitles := armadarrv1connect.NewSubtitlesServiceClient(client)
		detail, err := library.GetMovie(ctx, lookup)
		if err != nil {
			t.Fatal(err)
		}
		file := detail.GetMovie().GetFile()
		if !file.GetTranscodePending() || len(file.GetMissingSubtitles()) != 0 {
			t.Fatalf("scanned file before transcoding: %v", file)
		}
		// Stands in for the transcoding discovery, which needs FFmpeg.
		pool, err := database.Open(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		if _, err := pool.Exec(ctx, `UPDATE media_files SET transcode_pending=false WHERE id=$1`, file.GetId()); err != nil {
			t.Fatal(err)
		}
		english := file.GetSubtitleFiles()[0]
		if _, err := subtitles.DeleteSubtitle(ctx, &pb.DeleteSubtitleRequest{SubtitleFileId: english.GetId(), Generation: english.GetGeneration()}); err != nil {
			t.Fatal(err)
		}
		last := waitForLibraryTask(t, app.done, tasks, "subtitles.search", time.Time{})
		last = runLibraryTask(t, app.done, tasks, "subtitles.search", last)
		missing, err := subtitles.ListMissingSubtitles(ctx, &pb.ListMissingSubtitlesRequest{})
		if err != nil || len(missing.GetFiles()) != 1 || missing.GetFiles()[0].GetMediaFileId() != file.GetId() || !slices.Equal(missing.GetFiles()[0].GetLanguages(), []string{"en"}) {
			t.Fatalf("missing subtitles: %v, %v", missing, err)
		}
		result, err := subtitles.SearchSubtitles(ctx, &pb.SearchSubtitlesRequest{MediaFileId: file.GetId()})
		if err != nil || len(result.GetSubtitleFiles()) != 0 {
			t.Fatalf("search without accounts: %v, %v", result, err)
		}
		writeLibraryFixture(t, filepath.Join(titlePath, name+".en.srt"))
		previous = runLibraryTask(t, app.done, tasks, "library.scan", previous)
		runLibraryTask(t, app.done, tasks, "subtitles.search", last)
		missing, err = subtitles.ListMissingSubtitles(ctx, &pb.ListMissingSubtitlesRequest{})
		if err != nil || len(missing.GetFiles()) != 0 {
			t.Fatalf("after scan: %v, %v", missing, err)
		}
	})
	if _, err := library.DeleteTitle(t.Context(), &pb.DeleteTitleRequest{
		MediaKind: libraryMovieKind, Id: lookup.GetId(), ConfirmedPath: filepath.Join(root, "Before a rename"),
	}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("DeleteTitle with a stale path = %v, want FailedPrecondition", err)
	}
	if _, err := os.Stat(titlePath); err != nil {
		t.Fatalf("stale confirmation removed the folder: %v", err)
	}
	if err := os.RemoveAll(titlePath); err != nil {
		t.Fatal(err)
	}
	runLibraryTask(t, app.done, tasks, "library.scan", previous)
	missing, err := library.GetMovie(t.Context(), lookup)
	if err != nil || !missing.GetMovie().GetSummary().GetMissing() || missing.GetMovie().GetFile() != nil {
		t.Fatalf("GetMovie after removing folder = %v, %v", missing, err)
	}
	titleIssues := missing.GetMovie().GetIssues()
	if len(titleIssues) != 1 || titleIssues[0].GetReason() != "title_folder_missing" {
		t.Fatalf("GetMovie missing-folder issues = %v", titleIssues)
	}
	all, err := issues.ListIssues(t.Context(), &pb.ListIssuesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(all.GetIssues(), func(issue *pb.Issue) bool { return issue.GetId() == titleIssues[0].GetId() }) {
		t.Fatalf("title issue %d missing from ListIssues response", titleIssues[0].GetId())
	}
	if err := os.Remove(filepath.Join(root, "Unmatched")); err != nil {
		t.Fatal(err)
	}
	if _, err := library.DeleteTitle(t.Context(), &pb.DeleteTitleRequest{
		MediaKind: libraryMovieKind, Id: lookup.GetId(), ConfirmedPath: missing.GetMovie().GetPath(),
	}); connect.CodeOf(err) != connect.CodeInternal || !strings.Contains(err.Error(), "library root is unavailable") {
		t.Fatalf("DeleteTitle on an empty root = %v, want Internal naming the unavailable root", err)
	}
}

type subtitleHTTP struct{ searches atomic.Int32 }

func (s *subtitleHTTP) RoundTrip(req *http.Request) (*http.Response, error) {
	var body string
	switch req.URL.Hostname() {
	case "127.0.0.1":
		return http.DefaultTransport.RoundTrip(req)
	case "api.opensubtitles.com":
		if req.URL.Path != "/api/v1/subtitles" || req.URL.Query().Get("tmdb_id") != "600" {
			return nil, fmt.Errorf("unexpected provider request")
		}
		s.searches.Add(1)
		body = `{"data":[]}`
	case "translate.google.com":
		if req.URL.Query().Get("q") != "Bonjour" {
			return nil, fmt.Errorf("unexpected translation input")
		}
		body = `<div class="result-container">Hello</div>`
	default:
		return nil, fmt.Errorf("unexpected host %q", req.URL.Hostname())
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
}

func TestServerSearchesTranslatesAndChecksWithConfiguredIntegrations(t *testing.T) {
	ctx := t.Context()
	upstream := new(subtitleHTTP)
	original := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: upstream}
	t.Cleanup(func() { http.DefaultClient = original })
	bin := t.TempDir()
	model := filepath.Join(bin, "fixture.onnx")
	writeLibraryFixture(t, model)
	const helper = `#!/bin/sh
set -eu
[ "$2" = "$EXPECTED_MODEL" ] && [ -f "$2" ] || exit 1
touch "$2.called"
shift 3
printf '[[]'
shift
for file do printf ',[]'; done
printf ']\n'
`
	if err := os.WriteFile(filepath.Join(bin, "armadarr-silero-vad"), []byte(helper), 0o700); err != nil { //nolint:gosec // Test-only executable in a temporary directory.
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("EXPECTED_MODEL", model)
	db := dbtest.New(t)
	app := startWithEnv(t, db, unavailableGuide, map[string]string{"ARMADARR_VAD_MODEL": model})
	waitHealthy(t, app.health, app.done)
	client := profileClient(app)
	tasks := armadarrv1connect.NewTaskServiceClient(client)
	last := waitForLibraryTask(t, app.done, tasks, "subtitles.search", time.Time{})
	waitForLibraryTask(t, app.done, tasks, "library.scan", time.Time{})
	pool, err := database.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "Film")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "Film.mp4")
	importFFmpeg(t, video, "-c:v", "libx264", "-c:a", "aac", "-metadata:s:a:0", "language=fra")
	info, err := os.Stat(video)
	if err != nil {
		t.Fatal(err)
	}
	const cue = "1\n00:00:00,000 --> 00:00:01,000\n"
	source := filepath.Join(dir, "Film.fr.srt")
	writeImportFile(t, source, cue+"Bonjour\n")
	exec(`INSERT INTO root_folders(media_kind,path) VALUES ('movie',$1)`, root)
	exec(`WITH profile AS (INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
 VALUES('movie','Movies',false,'[]','',0,0,0,'movies') RETURNING id)
 INSERT INTO movies(tmdb_id,title,clean_title,year,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
 SELECT 600,'Film','film',2020,'','fr','en',$1,'released',id,now() FROM profile`, dir)
	exec(`INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,media_info,added_at,transcode_pending)
 VALUES (1,$1,$2,$3,'Unknown',1,'{"tracks":[{"index":1,"kind":"audio","language":"fra"}]}',now(),false)`, video, info.Size(), info.ModTime())
	exec(`INSERT INTO subtitle_files(media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at)
 VALUES(1,$1,'fr',false,false,'external',$2,now(),now())`, source, len(cue+"Bonjour\n"))
	accounts := armadarrv1connect.NewSubtitleProvidersServiceClient(client)
	listed, err := accounts.ListSubtitleProviders(ctx, &pb.ListSubtitleProvidersRequest{})
	if err != nil || len(listed.GetProviders()) == 0 || listed.GetProviders()[0].GetKind() != pb.SubtitleProviderKind_SUBTITLE_PROVIDER_KIND_OPEN_SUBTITLES_COM {
		t.Fatalf("list built-in providers: %v, %v", listed, err)
	}
	if _, err := accounts.UpdateSubtitleProvider(ctx, &pb.UpdateSubtitleProviderRequest{
		Id: listed.GetProviders()[0].GetId(), Enabled: new(true),
		CredentialChange: &pb.UpdateSubtitleProviderRequest_Credentials{Credentials: &pb.SubtitleProviderCredentials{
			ApiKey: "fixture-key", Username: "fixture", Password: "fixture",
		}},
	}); err != nil {
		t.Fatal(err)
	}
	api := armadarrv1connect.NewSubtitlesServiceClient(client)
	if _, err := api.SearchSubtitles(ctx, &pb.SearchSubtitlesRequest{MediaFileId: 1}); err != nil || upstream.searches.Load() != 1 {
		t.Fatalf("file-card search: %d requests, %v", upstream.searches.Load(), err)
	}
	translators := armadarrv1connect.NewSubtitleTranslationServiceClient(client)
	if _, err := translators.UpdateTranslationProvider(ctx, &pb.UpdateTranslationProviderRequest{
		Kind: pb.TranslationProviderKind_TRANSLATION_PROVIDER_KIND_GOOGLE_TRANSLATE, Enabled: new(true),
	}); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE media_files SET added_at=now()-interval '73 hours'`)
	runLibraryTask(t, app.done, tasks, "subtitles.search", last)
	if got := readImportFile(t, filepath.Join(dir, "Film.en.srt")); got != cue+"Hello\n\n" || upstream.searches.Load() != 2 {
		t.Fatalf("scheduled search: %d requests, translated bytes %q", upstream.searches.Load(), got)
	}
	result, err := api.CheckSubtitle(ctx, &pb.CheckSubtitleRequest{SubtitleFileId: 1})
	if err != nil || result.GetReason() != "weak_fit" {
		t.Fatalf("check with local detector: %v, %v", result, err)
	}
	if _, err := os.Stat(model + ".called"); err != nil {
		t.Fatal("the server did not invoke the configured detector")
	}
}

func TestLibraryRefreshRPCReportsConflictAndPreservesTheEpisodeFile(t *testing.T) {
	db := dbtest.New(t)
	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, sql := range []string{
		`INSERT INTO quality_profiles (media_kind, name, upgrade_allowed, items, cutoff, min_format_score, cutoff_format_score, min_upgrade_format_score, trash_id)
		 VALUES ('series', 'HD', true, '[]', '', 0, 0, 0, 'hd')`,
		`INSERT INTO series (tmdb_id, tvdb_id, title, clean_title, overview, original_language, metadata_language, status, series_type, path, season_folder, quality_profile_id, added_at)
		 VALUES (123, 500, 'Before refresh', 'before refresh', '', 'en', 'en', 'continuing', 'standard', '/shows/Show', true, 1, now())`,
		`INSERT INTO seasons VALUES (1, 1, true)`,
		`INSERT INTO media_files (series_id, path, size_bytes, modified_at, quality, quality_revision, added_at)
		 VALUES (1, '/shows/Show/S01E04.mkv', 10, now(), 'Unknown', 1, now())`,
		`INSERT INTO episodes (series_id, season_number, episode_number, tvdb_id, title, overview, aired_at, media_file_id)
		 VALUES (1, 1, 4, 104, 'Previously catalogued', '', now() - interval '3 days', 1)`,
		`INSERT INTO task_runs (name, started_at, finished_at, failures) VALUES ('library.refresh', now(), now(), 0)`,
	} {
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	var recovered atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/123":
			_, _ = fmt.Fprint(w, `{"name":"After refresh","original_language":"en","status":"Returning Series","external_ids":{"tvdb_id":500}}`)
		case "/login":
			_, _ = fmt.Fprint(w, `{"data":{"token":"test"}}`)
		case "/series/500/extended":
			_, _ = fmt.Fprint(w, `{"data":{"seasons":[{"number":1,"type":{"type":"official"}}]}}`)
		case "/series/500/episodes/official/eng":
			if recovered.Load() {
				_, _ = fmt.Fprint(w, `{"data":{"episodes":[{"id":104,"seasonNumber":1,"number":4,"name":"Retained"},{"id":205,"seasonNumber":1,"number":5,"name":"New"}]}}`)
			} else {
				_, _ = fmt.Fprint(w, `{"data":{"episodes":[{"id":205,"seasonNumber":1,"number":4,"name":"Conflict"}]}}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	app := startWithEnv(t, db, unavailableGuide, map[string]string{"TMDB_API_URL": provider.URL, "TVDB_API_URL": provider.URL})
	waitHealthy(t, app.health, app.done)
	client := profileClient(app)
	taskClient := armadarrv1connect.NewTaskServiceClient(client)
	library := armadarrv1connect.NewLibraryServiceClient(client)
	prior := waitForLibraryTask(t, app.done, taskClient, "library.refresh", time.Time{})
	runLibraryTask(t, app.done, taskClient, "library.refresh", prior)
	get := &pb.GetSeriesRequest{Id: 1}
	series, err := library.GetSeries(t.Context(), get)
	if err != nil || series.GetSeries().GetSummary().GetTitle() != "Before refresh" {
		t.Fatalf("GetSeries after conflicting refresh = %v, %v", series, err)
	}
	issues := series.GetSeries().GetIssues()
	if len(issues) != 1 || issues[0].GetReason() != "episode_number_conflict" || issues[0].GetParams()["retainedId"] != "104" || issues[0].GetParams()["incomingId"] != "205" {
		t.Fatalf("GetSeries conflict issue = %v, want both TVDB episode IDs", issues)
	}
	refresh := &pb.RefreshTitleRequest{MediaKind: pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_SERIES, Id: 1}
	if _, err := library.RefreshTitle(t.Context(), refresh); connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "S01E04") {
		t.Fatalf("RefreshTitle = %v, want FailedPrecondition naming S01E04", err)
	}
	recovered.Store(true)
	if _, err := library.RefreshTitle(t.Context(), refresh); err != nil {
		t.Fatal(err)
	}
	series, err = library.GetSeries(t.Context(), get)
	if err != nil || series.GetSeries().GetSummary().GetTitle() != "After refresh" || len(series.GetSeries().GetIssues()) != 0 {
		t.Fatalf("GetSeries after recovery = %v, %v", series, err)
	}
	seasons := series.GetSeries().GetSeasons()
	files := series.GetSeries().GetFiles()
	if len(seasons) != 1 || len(seasons[0].GetEpisodes()) != 2 || len(files) != 1 || seasons[0].GetEpisodes()[0].GetFileId() != files[0].GetId() {
		t.Fatalf("GetSeries lost the retained episode's file: %v", series)
	}
	if episode := seasons[0].GetEpisodes()[0]; episode.GetId() != 1 {
		t.Fatalf("retained episode ID = %d, want library ID 1", episode.GetId())
	}
}

func runLibraryTask(t *testing.T, done <-chan error, api armadarrv1connect.TaskServiceClient, name string, previous time.Time) time.Time {
	t.Helper()
	if _, err := api.RunTask(t.Context(), &pb.RunTaskRequest{Name: name}); err != nil {
		t.Fatal(err)
	}
	return waitForLibraryTask(t, done, api, name, previous)
}

func waitForLibraryTask(t *testing.T, done <-chan error, api armadarrv1connect.TaskServiceClient, name string, previous time.Time) time.Time {
	t.Helper()
	var finished time.Time
	eventually(t, done, name, func() bool {
		res, err := api.ListTasks(t.Context(), &pb.ListTasksRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range res.GetTasks() {
			if task.GetName() != name || task.GetState() != pb.TaskState_TASK_STATE_IDLE || task.GetFinishedAt() == nil || !task.GetFinishedAt().AsTime().After(previous) {
				continue
			}
			if task.GetFailure() != nil {
				t.Fatalf("%s failed: %v", name, task.GetFailure())
			}
			finished = task.GetFinishedAt().AsTime()
			return true
		}
		return false
	})
	return finished
}

func writeLibraryFixture(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("library fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func useLibraryProbe(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	const fixture = `#!/bin/sh
for argument do
  if [ "$argument" = -show_frames ]; then
    printf '%s\n' '{"frames":[{}]}'
    exit
  fi
done
if [ -n "${ARMADARR_TEST_PROBE_LOG-}" ]; then
  printf 'probe\n' >> "$ARMADARR_TEST_PROBE_LOG"
fi
printf '%s\n' '{"format":{"format_name":"matroska,webm"},"streams":[{"index":0,"codec_type":"video","codec_name":"hevc","width":1920,"height":1080},{"index":1,"codec_type":"audio","codec_name":"aac","tags":{"language":"jpn"}},{"index":2,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"eng"},"disposition":{"forced":1}}]}'
`
	if err := os.WriteFile(filepath.Join(dir, "ffprobe"), []byte(fixture), 0o700); err != nil { //nolint:gosec // The server executes this fixture.
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}
