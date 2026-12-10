package main

import (
	"context"
	"maps"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

func TestProfileRemovalRejectsUsedProfilesAndSyncRollsBackALateReference(t *testing.T) {
	db := dbtest.New(t)
	stub := newGuideStub(t, guideArchive(t, "c1", selectionGuideFiles()))
	var hold atomic.Bool
	downloading, release := make(chan struct{}), make(chan struct{})
	api, app := startProfiles(t, db, func(ctx context.Context) (*trash.Guide, error) {
		if hold.Swap(false) {
			close(downloading)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return stub.download(ctx)
	})
	first := waitProfileRun(t, api, time.Time{})
	both := movieSelection()
	both.Movie.QualityProfiles = append(both.Movie.QualityProfiles, &pb.SelectedQualityProfile{TrashId: "two"})
	before := saveProfileSelection(t, api, both, first)
	client := profileClient(app)
	profiles := armadarrv1connect.NewProfileServiceClient(client)
	stored := readProfiles(t, profiles, movieKind)
	mainID := stored["Main"].GetSummary().GetId()
	if mainID == 0 || stored["Second"] == nil {
		t.Fatalf("initial profiles were not synced: %v", stored)
	}

	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	useProfile := func(tmdbID int, path string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), `INSERT INTO movies
			(tmdb_id, title, clean_title, overview, original_language, metadata_language, path, minimum_availability, quality_profile_id, added_at)
			VALUES ($1, 'Film', 'film', '', 'en', 'en', $2, 'released', $3, now())`, tmdbID, path, mainID); err != nil {
			t.Fatal(err)
		}
	}
	moveTitle := func() {
		t.Helper()
		if _, err := pool.Exec(t.Context(), `UPDATE movies SET quality_profile_id = $1`, stored["Second"].GetSummary().GetId()); err != nil {
			t.Fatal(err)
		}
	}
	useProfile(1, "/movies/first")
	if got := readProfiles(t, profiles, movieKind)["Main"].GetSummary().GetTitleCount(); got != 1 {
		t.Fatalf("Main title count = %d, want 1", got)
	}
	kept := &pb.ProfileSyncSettings{Movie: &pb.ProfileKindSelection{QualityProfiles: []*pb.SelectedQualityProfile{{TrashId: "two"}}}}
	_, err = api.UpdateSyncSettings(t.Context(), &pb.UpdateSyncSettingsRequest{Settings: kept})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "Main") {
		t.Fatalf("removing referenced Main = %v, want FailedPrecondition naming the profile", err)
	}
	saved, err := api.GetSyncSettings(t.Context(), &pb.GetSyncSettingsRequest{})
	expected := proto.CloneOf(both.Movie)
	expected.MediaNaming = &pb.SelectedMediaNaming{Movie: "standard"}
	if err != nil || !proto.Equal(saved.GetSettings().GetMovie(), expected) {
		t.Fatalf("refused removal changed selection: %v, %v", saved, err)
	}

	moveTitle()
	hold.Store(true)
	if _, err := api.UpdateSyncSettings(t.Context(), &pb.UpdateSyncSettingsRequest{Settings: kept}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-downloading:
	case <-time.After(5 * time.Second):
		t.Fatal("saving a selection did not request a sync")
	}
	useProfile(2, "/movies/late")
	close(release)
	after := waitProfileRun(t, api, before.GetTask().GetFinishedAt().AsTime())
	assertProfileIssues(t, client, map[string]string{"movie/one": "profile_in_use"})
	still := readProfiles(t, profiles, movieKind)
	for name, profile := range stored {
		got := proto.CloneOf(still[name])
		if got == nil || got.GetSummary() == nil {
			t.Fatalf("referenced profile sync deleted %s", name)
		}
		got.Summary.TitleCount = 0
		if !proto.Equal(got, profile) {
			t.Fatalf("referenced profile sync changed %s", name)
		}
	}
	moveTitle()
	requestProfileSync(t, api, after)
	remaining := readProfiles(t, profiles, movieKind)
	if len(remaining) != 1 || remaining["Second"].GetSummary().GetId() != stored["Second"].GetSummary().GetId() {
		t.Fatalf("profiles after removing Main = %v", remaining)
	}
	var formats []string
	if err := pool.QueryRow(t.Context(), `SELECT array_agg(trash_id ORDER BY trash_id) FROM custom_formats WHERE media_kind = 'movie'`).Scan(&formats); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(formats, []string{"common"}) {
		t.Fatalf("unused formats were not removed or shared format was lost: %v", formats)
	}
	assertProfileIssues(t, client, nil)
}

func TestProfileSyncReconcilesSkipsAndKeepsThemOnFailedApplies(t *testing.T) {
	good := selectionGuideFiles()
	good["radarr/cf/other"] = formatFixture("other", "Other", "other")
	good["radarr/cf-groups/other"] = `{"trash_id":"other-group","name":"Other group","quality_profiles":{"include":{"Main":"one"}},"custom_formats":[{"trash_id":"other","default":true}]}`
	stub := newGuideStub(t, guideArchive(t, "good", good))
	db := dbtest.New(t)
	api, app := startProfiles(t, db, stub.download)
	first := waitProfileRun(t, api, time.Time{})
	selection := movieSelection()
	selection.Movie.CustomFormatGroups.Add[0].Exclude = []string{"optional"}
	selection.Movie.CustomFormatGroups.Add = append(selection.Movie.CustomFormatGroups.Add, &pb.AddedFormatGroup{TrashId: "other-group"})
	selection.Movie.QualityDefinition.Qualities = []*pb.QualitySizeOverride{{Name: "WEBDL-1080p", Max: &pb.QualitySizeLimit{Limit: &pb.QualitySizeLimit_Value{Value: 60}}}}
	before := saveProfileSelection(t, api, selection, first)
	client := profileClient(app)
	profiles := armadarrv1connect.NewProfileServiceClient(client)
	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	assertRow := func(id string, want bool) {
		t.Helper()
		var present bool
		if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM custom_formats WHERE media_kind = 'movie' AND trash_id = $1)`, id).Scan(&present); err != nil || present != want {
			t.Fatalf("custom format %s present = %v, %v; want %v", id, present, err, want)
		}
	}
	assertRow("prior", true)
	badPatterns := maps.Clone(good)
	badPatterns["radarr/cf/prior"] = formatFixture("prior", "Prior", "(?<=x")
	badPatterns["radarr/cf/dupe1"] = formatFixture("dupe1", "Duplicate", "one")
	badPatterns["radarr/cf/dupe2"] = formatFixture("dupe2", "Duplicate", "two")
	badPatterns["radarr/quality-profiles/one"] = strings.Replace(good["radarr/quality-profiles/one"], `"Prior":"prior"`, `"Prior":"prior","First":"dupe1","Second":"dupe2"`, 1)
	stub.setBody(guideArchive(t, "bad-patterns", badPatterns))
	before = requestProfileSync(t, api, before)
	assertProfileIssues(t, client, map[string]string{
		"movie/skipped/prior": "invalid_pattern", "movie/skipped/Duplicate": "duplicate_custom_format_name",
	})
	for _, id := range []string{"prior", "dupe1", "dupe2"} {
		assertRow(id, false)
	}
	if got := formatScores(readProfiles(t, profiles, movieKind)["Main"]); len(got) != 3 {
		t.Fatalf("scores after skipped formats = %v, want Common, Required and Other", got)
	}

	drift := maps.Clone(good)
	drift["radarr/cf-groups/group"] = strings.Replace(good["radarr/cf-groups/group"], `"trash_id":"optional"`, `"trash_id":"optional","required":true`, 1)
	drift["radarr/cf-groups/other"] = strings.Replace(good["radarr/cf-groups/other"], `"Main":"one"`, `"Second":"two"`, 1)
	drift["radarr/quality-size/preset"] = strings.Replace(good["radarr/quality-size/preset"], `"min":10,"preferred":20`, `"min":80,"preferred":90`, 1)
	stub.setBody(guideArchive(t, "drift", drift))
	before = requestProfileSync(t, api, before)
	skipped := map[string]string{
		"movie/skipped/optional": "required_format_excluded", "movie/skipped/other-group": "group_not_applicable",
		"movie/skipped/WEBDL-1080p": "quality_size_out_of_order",
	}
	assertProfileIssues(t, client, skipped)
	snapshot := readProfiles(t, profiles, movieKind)["Main"]
	if got := formatScores(snapshot); !reflect.DeepEqual(got, map[string]int32{"Common": 30, "Prior": 30, "Required": 30, "Optional": 30}) {
		t.Fatalf("scores after drift = %v, want required Optional and no Other", got)
	}
	assertRow("other", false)
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM quality_definitions WHERE media_kind = 'movie'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("movie size definitions after drift = %d, %v; want no row", count, err)
	}

	missing := maps.Clone(good)
	delete(missing, "radarr/quality-profiles/one")
	invalid := maps.Clone(good)
	invalid["radarr/quality-profiles/one"] = strings.ReplaceAll(good["radarr/quality-profiles/one"], "WEBDL-1080p", "Not a Radarr quality")
	broken := guideArchive(t, "truncated", good)
	for _, tc := range []struct {
		body         []byte
		kindReason   string
		failedRun    bool
		appliedIndex string
	}{
		{guideArchive(t, "missing", missing), "unknown_trash_id", false, "missing"},
		{guideArchive(t, "invalid", invalid), "invalid_guide_profile", false, "invalid"},
		{broken[:len(broken)-5], "invalid_guide_profile", true, "invalid"},
	} {
		stub.setBody(tc.body)
		before = requestProfileSync(t, api, before)
		want := maps.Clone(skipped)
		want["movie/one"] = tc.kindReason
		if tc.failedRun {
			want["run/guide"] = "guide_unavailable"
		}
		assertProfileIssues(t, client, want)
		if (before.GetTask().GetFailure() != nil) != tc.failedRun || before.GetGuideCommit() != tc.appliedIndex {
			t.Fatalf("status after failed apply = %v, want commit %q and failed run %v", before, tc.appliedIndex, tc.failedRun)
		}
		if got := readProfiles(t, profiles, movieKind)["Main"]; !proto.Equal(got, snapshot) {
			t.Fatalf("failed apply applied changes to Main: %v", got)
		}
	}
	stub.setBody(guideArchive(t, "good-again", good))
	after := requestProfileSync(t, api, before)
	if after.GetTask().GetFailure() != nil || after.GetGuideCommit() != "good-again" {
		t.Fatalf("good sync did not clear run failure: %v", after)
	}
	assertProfileIssues(t, client, nil)
}

func requestProfileSync(t *testing.T, api armadarrv1connect.ProfileSyncServiceClient, before *pb.GetSyncStatusResponse) *pb.GetSyncStatusResponse {
	t.Helper()
	if _, err := api.SyncNow(t.Context(), &pb.SyncNowRequest{}); err != nil {
		t.Fatal(err)
	}
	return waitProfileRun(t, api, before.GetTask().GetFinishedAt().AsTime())
}

func assertProfileIssues(t *testing.T, client *connect.Client, want map[string]string) {
	t.Helper()
	reply, err := armadarrv1connect.NewIssueServiceClient(client).ListIssues(t.Context(), &pb.ListIssuesRequest{IncludeDismissed: true})
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string)
	for _, issue := range reply.GetIssues() {
		if issue.GetSource() == "profiles.sync" {
			got[issue.GetScope()+"/"+issue.GetSubject()] = issue.GetReason()
		}
	}
	if !maps.Equal(got, want) {
		t.Fatalf("profile issues = %v, want %v", got, want)
	}
}
