package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/proto"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

const movieKind = pb.ProfileMediaKind_PROFILE_MEDIA_KIND_MOVIE

func TestProfilesUnavailableBeforeGuide(t *testing.T) {
	api, _ := startProfiles(t, dbtest.New(t), unavailableGuide)
	if _, err := api.GetGuide(t.Context(), &pb.GetGuideRequest{}); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("GetGuide before download = %v, want Unavailable", err)
	}
	if _, err := api.UpdateSyncSettings(t.Context(), &pb.UpdateSyncSettingsRequest{}); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("UpdateSyncSettings before download = %v, want Unavailable", err)
	}
}

func TestProfileSelectionRejectsInvalidInputs(t *testing.T) {
	stub := newGuideStub(t, guideArchive(t, "c2", selectionGuideFiles()))
	db := dbtest.New(t)
	api, _ := startProfiles(t, db, stub.download)
	waitProfileRun(t, api, time.Time{})
	before, err := api.GetSyncSettings(t.Context(), &pb.GetSyncSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, message string
		change        func(*pb.ProfileSyncSettings)
	}{
		{"id from other media kind", "unknown", func(settings *pb.ProfileSyncSettings) {
			settings.Series = &pb.ProfileKindSelection{QualityProfiles: []*pb.SelectedQualityProfile{{TrashId: "one"}}}
		}},
		{"format outside the group", "does not contain the format", func(settings *pb.ProfileSyncSettings) {
			settings.Movie.CustomFormatGroups.Add[0].Select = []string{"common"}
		}},
		{"duplicate profile", "twice", func(settings *pb.ProfileSyncSettings) {
			settings.Movie.QualityProfiles = append(settings.Movie.QualityProfiles, &pb.SelectedQualityProfile{TrashId: "one"})
		}},
		{"group both added and skipped", "skip", func(settings *pb.ProfileSyncSettings) {
			settings.Movie.CustomFormatGroups.Skip = []string{"group"}
		}},
		{"explicit select and select all", "select_all", func(settings *pb.ProfileSyncSettings) {
			group := settings.Movie.CustomFormatGroups.Add[0]
			group.Select, group.SelectAll = []string{"optional"}, true
		}},
		{"format selected and excluded", "exclude", func(settings *pb.ProfileSyncSettings) {
			group := settings.Movie.CustomFormatGroups.Add[0]
			group.Select, group.Exclude = []string{"optional"}, []string{"optional"}
		}},
		{"required format excluded", "required", func(settings *pb.ProfileSyncSettings) {
			settings.Movie.CustomFormatGroups.Add[0].Exclude = []string{"must"}
		}},
		{"ratio above one", "preferred_ratio", func(settings *pb.ProfileSyncSettings) {
			settings.Movie.QualityDefinition.PreferredRatio = new(1.5)
		}},
		{"unlimited preferred with numeric max", "size", func(settings *pb.ProfileSyncSettings) {
			settings.Movie.QualityDefinition.Qualities = []*pb.QualitySizeOverride{{
				Name:      "WEBDL-1080p",
				Preferred: &pb.QualitySizeLimit{Limit: &pb.QualitySizeLimit_Unlimited{Unlimited: &pb.UnlimitedQualitySize{}}},
			}}
		}},
		{"group excludes selected profile", "selected profile", func(settings *pb.ProfileSyncSettings) {
			settings.Movie.CustomFormatGroups.Add[0].TrashId = "other-group"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := movieSelection()
			tc.change(settings)
			_, err := api.UpdateSyncSettings(t.Context(), &pb.UpdateSyncSettingsRequest{Settings: settings})
			if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("UpdateSyncSettings = %v, want InvalidArgument naming %q", err, tc.message)
			}
			after, err := api.GetSyncSettings(t.Context(), &pb.GetSyncSettingsRequest{})
			if err != nil || !proto.Equal(after, before) {
				t.Fatalf("invalid selection changed stored settings: %v, %v", after, err)
			}
		})
	}
	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var stored bool
	if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM settings WHERE key = 'profiles.trash_sync')`).Scan(&stored); err != nil || stored {
		t.Fatalf("invalid updates stored a selection: stored=%v, %v", stored, err)
	}
	if got := stub.requests.Load(); got != 1 {
		t.Fatalf("requests after invalid updates = %d, want only the initial download", got)
	}
}

func TestProfileGuideCommitPersistsAcrossRestartAndOldFormatRefreshes(t *testing.T) {
	db := dbtest.New(t)
	stub := newGuideStub(t, guideArchive(t, "c1", selectionGuideFiles()))
	api, app := startProfiles(t, db, stub.download)
	waitProfileRun(t, api, time.Time{})
	app.stop(t)

	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	finished := time.Now().Add(-time.Second).Truncate(time.Microsecond)
	nextSync := time.Date(finished.Year(), finished.Month(), finished.Day(), 5, 0, 0, 0, time.Local)
	if !nextSync.After(finished) {
		nextSync = nextSync.AddDate(0, 0, 1)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE task_runs SET started_at = $1, finished_at = $2 WHERE name = 'profiles.sync'`, finished.Add(-time.Second), finished); err != nil {
		t.Fatal(err)
	}
	stub.setBody(guideArchive(t, "c2", selectionGuideFiles()))
	api, app = startProfiles(t, db, stub.download)
	status := waitProfileRun(t, api, finished.Add(-time.Second))
	guide, err := api.GetGuide(t.Context(), &pb.GetGuideRequest{})
	if err != nil || guide.GetGuideCommit() != "c1" || guide.GetMovie() == nil || guide.GetSeries() == nil {
		t.Fatalf("GetGuide on new server = %v, %v; want stored c1 for both kinds", guide, err)
	}
	if status.GetGuideCommit() != "c1" || !status.GetTask().GetFinishedAt().AsTime().Equal(finished) || !status.GetTask().GetNextAt().AsTime().Equal(nextSync) {
		t.Fatalf("status after restart = %v; want c1, finish %v, next sync at %v", status, finished, nextSync)
	}
	app.stop(t)
	if got := stub.requests.Load(); got != 1 {
		t.Fatalf("downloads after restart = %d, want only the initial c1 download", got)
	}

	if _, err := pool.Exec(t.Context(), `UPDATE trash_guide_indexes SET format = 1, entries = (entries::jsonb - 'Naming')::text`); err != nil {
		t.Fatal(err)
	}
	received, release := make(chan struct{}), make(chan struct{})
	blocking := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-received:
		default:
			close(received)
		}
		select {
		case <-release:
			stub.serve(w, r)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(blocking.Close)
	api, _ = startProfiles(t, db, func(ctx context.Context) (*trash.Guide, error) {
		return trash.Download(ctx, blocking.Client(), blocking.URL)
	})
	if _, err := api.GetGuide(t.Context(), &pb.GetGuideRequest{}); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("GetGuide on old format = %v, want Unavailable", err)
	}
	select {
	case <-received:
	case <-time.After(5 * time.Second):
		t.Fatal("startup did not request an immediate download for the old index format")
	}
	close(release)
	status = waitProfileRun(t, api, finished)
	if status.GetGuideCommit() != "c2" {
		t.Fatalf("latest guide commit = %q, want c2", status.GetGuideCommit())
	}
	rows, err := pool.Query(t.Context(), `SELECT media_kind::text FROM trash_guide_indexes WHERE guide_commit = 'c2' ORDER BY media_kind`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var kinds []string
	for rows.Next() {
		var kind string
		if err := rows.Scan(&kind); err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, kind)
	}
	if err := rows.Err(); err != nil || !slices.Equal(kinds, []string{"movie", "series"}) {
		t.Fatalf("index rows under c2 = %v, %v", kinds, err)
	}
}

func startProfiles(t *testing.T, db config.Postgres, download func(context.Context) (*trash.Guide, error)) (armadarrv1connect.ProfileSyncServiceClient, *started) {
	t.Helper()
	app := startWithGuide(t, db, download)
	waitHealthy(t, app.health, app.done)
	return armadarrv1connect.NewProfileSyncServiceClient(profileClient(app)), app
}

func profileClient(app *started) *connect.Client {
	return connect.NewClient(connecthttp.NewTransport(http.DefaultClient, "http://"+app.listeners[0]+"/api"))
}

func waitProfileRun(t *testing.T, api armadarrv1connect.ProfileSyncServiceClient, after time.Time) *pb.GetSyncStatusResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		status, err := api.GetSyncStatus(ctx, &pb.GetSyncStatusRequest{})
		if err != nil {
			t.Fatal(err)
		}
		task := status.GetTask()
		if task.GetState() == pb.TaskState_TASK_STATE_IDLE && task.GetFinishedAt() != nil && task.GetFinishedAt().AsTime().After(after) {
			return status
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("profile sync did not finish")
	return nil
}

type guideStub struct {
	server   *httptest.Server
	body     atomic.Pointer[[]byte]
	requests atomic.Int32
}

func newGuideStub(t *testing.T, fixture []byte) *guideStub {
	t.Helper()
	stub := new(guideStub)
	stub.setBody(fixture)
	stub.server = httptest.NewServer(http.HandlerFunc(stub.serve))
	t.Cleanup(stub.server.Close)
	return stub
}

func (stub *guideStub) setBody(body []byte) { stub.body.Store(&body) }

func (stub *guideStub) serve(w http.ResponseWriter, _ *http.Request) {
	stub.requests.Add(1)
	_, _ = w.Write(*stub.body.Load())
}

func (stub *guideStub) download(ctx context.Context) (*trash.Guide, error) {
	return trash.Download(ctx, stub.server.Client(), stub.server.URL)
}

func guideArchive(t *testing.T, commit string, files map[string]string) []byte {
	t.Helper()
	var body bytes.Buffer
	gzipWriter := gzip.NewWriter(&body)
	archive := tar.NewWriter(gzipWriter)
	if err := archive.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": commit}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		data := files[name]
		if err := archive.WriteHeader(&tar.Header{Name: "Guides-master/docs/json/" + name + ".json", Size: int64(len(data)), Mode: 0o600}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes()
}

func movieSelection() *pb.ProfileSyncSettings {
	return &pb.ProfileSyncSettings{Movie: &pb.ProfileKindSelection{
		QualityProfiles:    []*pb.SelectedQualityProfile{{TrashId: "one"}},
		CustomFormatGroups: &pb.SelectedFormatGroups{Add: []*pb.AddedFormatGroup{{TrashId: "group"}}},
		QualityDefinition:  &pb.SelectedQualityDefinition{Type: "preset"},
	}}
}

func selectionGuideFiles() map[string]string {
	return map[string]string{
		movieNamingPath:               `{"file":{"standard":"{Movie CleanTitle}"}}`,
		seriesNamingPath:              `{"season":{"default":"Season {season:00}"},"episodes":{"standard":{"default":"{Episode CleanTitle}"},"daily":{"default":"{Air-Date}"},"anime":{"default":"{absolute:000}"}}}`,
		"radarr/quality-profiles/one": `{"trash_id":"one","name":"Main","cutoff":"WEBDL-1080p","items":[{"name":"WEBDL-1080p","allowed":true}],"formatItems":{"Common":"common","Prior":"prior"}}`,
		"radarr/quality-profiles/two": `{"trash_id":"two","name":"Second","cutoff":"WEBRip-1080p","items":[{"name":"WEBRip-1080p","allowed":true}],"formatItems":{"Common":"common"}}`,
		"radarr/cf/common":            formatFixture("common", "Common", "common"),
		"radarr/cf/prior":             formatFixture("prior", "Prior", "prior"),
		"radarr/cf/must":              formatFixture("must", "Required", "required"),
		"radarr/cf/optional":          formatFixture("optional", "Optional", "optional"),
		"radarr/cf-groups/group":      `{"trash_id":"group","name":"Main group","quality_profiles":{"include":{"Main":"one"}},"custom_formats":[{"trash_id":"must","required":true},{"trash_id":"optional"}]}`,
		"radarr/cf-groups/other":      `{"trash_id":"other-group","name":"Other group","quality_profiles":{"include":{"Second":"two"}},"custom_formats":[]}`,
		"radarr/quality-size/preset":  `{"trash_id":"size","type":"preset","qualities":[{"quality":"WEBDL-1080p","min":10,"preferred":20,"max":100}]}`,
		"sonarr/quality-profiles/web": `{"trash_id":"sonarr","name":"Series","cutoff":"WEBDL-1080p","items":[{"name":"WEBDL-1080p","allowed":true}]}`,
	}
}

func formatFixture(id, name, pattern string) string {
	return fmt.Sprintf(`{"trash_id":%q,"name":%q,"trash_scores":{"default":30},"specifications":[{"implementation":"ReleaseTitleSpecification","fields":{"value":%q}}]}`, id, name, pattern)
}
