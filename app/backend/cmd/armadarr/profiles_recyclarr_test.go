package main

import (
	"os"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestProfileSyncAppliesRecyclarrMovieAndSeriesSelection(t *testing.T) {
	body, err := os.ReadFile("testdata/trash-guide.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	stub := newGuideStub(t, body)
	db := dbtest.New(t)
	api, app := startProfiles(t, db, stub.download)
	first := waitProfileRun(t, api, time.Time{})
	run := saveProfileSelection(t, api, recyclarrSelection(), first)
	if failure := run.GetTask().GetFailure(); failure != nil {
		t.Fatalf("selection sync failed: %v", failure)
	}
	client := armadarrv1connect.NewProfileServiceClient(profileClient(app))
	movies, series := readProfiles(t, client, movieKind), readProfiles(t, client, pb.ProfileMediaKind_PROFILE_MEDIA_KIND_SERIES)
	if len(movies) != 1 || len(series) != 2 {
		t.Fatalf("synced profile counts = %d movies and %d series, want 1 and 2", len(movies), len(series))
	}
	movie := movies["[SQP] SQP-1 WEB (1080p)"]
	if movie.GetMinFormatScore() != 10 || movie.GetCutoffFormatScore() != 10000 || movie.GetMinUpgradeFormatScore() != 1 ||
		movie.GetCutoff() != "Bluray|WEB-1080p" || !movie.GetUpgradeAllowed() {
		t.Fatalf("movie profile = %v; want the guide's cutoff and upgrade values with min score 10", movie.GetSummary())
	}
	var gotItems []string
	for _, item := range movie.GetItems() {
		gotItems = append(gotItems, item.GetName())
	}
	wantItems := []string{
		"Bluray|WEB-1080p", "WEB 720p", "Bluray-720p", "Raw-HD", "BR-DISK", "Remux-2160p", "Bluray-2160p", "WEB 2160p",
		"HDTV-2160p", "Remux-1080p", "HDTV-1080p", "HDTV-720p", "Bluray-576p", "Bluray-480p", "WEB 480p", "DVD-R", "DVD",
		"SDTV", "DVDSCR", "REGIONAL", "TELECINE", "TELESYNC", "CAM", "WORKPRINT", "Unknown",
	}
	if !slices.Equal(gotItems, wantItems) || !slices.Equal(movie.GetItems()[0].GetQualities(), []string{"Bluray-1080p", "WEBRip-1080p", "WEBDL-1080p"}) {
		t.Fatalf("movie guide ladder = %v, want guide order %v", gotItems, wantItems)
	}
	wantScores := map[string]int32{
		"TrueHD ATMOS": -10000, "DTS X": -10000, "ATMOS (undefined)": 0, "DD+ ATMOS": 135, "TrueHD": -10000, "DTS-HD MA": -10000,
		"FLAC": 0, "PCM": 0, "DTS-HD HRA": -10000, "DD+": 125, "DTS-ES": 0, "DTS": 0, "AAC": 0, "DD": 115, "2.0 Stereo": -175,
		"BHDStudio": 550, "hallowed": 600, "WEB Tier 01": 1700, "WEB Tier 02": 1650, "WEB Tier 03": 1600, "HD Bluray Tier 01": 1100,
		"HD Bluray Tier 02": 1050, "HD Bluray Tier 03": 1000, "Repack/Proper": 5, "Repack2": 6, "Repack3": 7, "BR-DISK": -10000,
		"LQ": -10000, "LQ (Release Title)": -10000, "x265 (HD)": -10000, "3D": -10000, "AV1": -10000, "1080p": 50, "720p": 5, "AMZN": 0,
	}
	movieScores := formatScores(movie)
	for name, want := range wantScores {
		if score, ok := movieScores[name]; !ok || score != want {
			t.Errorf("movie format %q score = %d (present %v), want %d", name, score, ok, want)
		}
	}
	for _, name := range []string{"Bad Dual Groups", "Black and White Editions", "Extras", "Generated Dynamic HDR", "Line/Mic Dubbed", "No-RlsGroup", "Sing-Along Versions", "Upscaled"} {
		if _, ok := movieScores[name]; !ok {
			t.Errorf("movie format %q is missing", name)
		}
	}
	for _, name := range []string{"10bit", "Obfuscated", "Retags", "Scene"} {
		if _, ok := movieScores[name]; ok {
			t.Errorf("unselected movie format %q was synced", name)
		}
	}
	web, anime := formatScores(series["WEB-1080p"]), formatScores(series["[Anime] Remux-1080p"])
	for _, name := range []string{"HD Streaming Boost", "UHD Streaming Boost", "Bad Dual Groups", "BR-DISK", "BR-DISK (BTN)", "Extras", "LQ", "LQ (Release Title)", "Upscaled", "Season Pack"} {
		if _, ok := web[name]; !ok {
			t.Errorf("WEB-1080p did not score %q from an added group", name)
		}
		if _, ok := anime[name]; ok {
			t.Errorf("anime profile scored %q from a group that does not include it", name)
		}
	}
	if _, ok := anime["AV1"]; !ok {
		t.Error("anime profile lost the AV1 format it lists directly")
	}
	for _, name := range []string{"AMZN", "ATV", "ATVP", "CC", "DCU", "DSNP", "HBO", "HMAX", "HULU", "iT", "MAX", "NF", "PCOK", "PMTP", "PLAY", "ROKU", "SHO", "STAN", "SYFY"} {
		_, inWeb := web[name]
		_, inAnime := anime[name]
		if !inWeb || !inAnime {
			t.Errorf("default General format %q was not scored in both series profiles", name)
		}
	}

	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for _, want := range []struct {
		kind      string
		min, pref float64
		max       *float64
	}{{"movie", 12.5, 25, new(60.0)}, {"series", 15, 505, nil}} {
		var minimum, preferred float64
		var maximum *float64
		if err := pool.QueryRow(t.Context(), `SELECT min_size, preferred_size, max_size FROM quality_definitions
			WHERE media_kind = $1 AND quality = 'WEBDL-1080p'`, want.kind).Scan(&minimum, &preferred, &maximum); err != nil {
			t.Fatal(err)
		}
		if minimum != want.min || preferred != want.pref || (maximum == nil) != (want.max == nil) || maximum != nil && *maximum != *want.max {
			t.Errorf("%s WEBDL-1080p = %v min, %v preferred, %v max; want %+v", want.kind, minimum, preferred, maximum, want)
		}
	}
}

func recyclarrSelection() *pb.ProfileSyncSettings {
	return &pb.ProfileSyncSettings{
		Movie: &pb.ProfileKindSelection{
			QualityProfiles: []*pb.SelectedQualityProfile{{TrashId: "90a3370d2d30cbaf08d9c23b856a12c8", MinFormatScore: new(int32(10))}},
			CustomFormatGroups: &pb.SelectedFormatGroups{Add: []*pb.AddedFormatGroup{{TrashId: "15b1cf0b6f1a1493856a4355907affee", Select: []string{
				"b6832f586342ef70d9c128d40c07b872", "cc444569854e9de0b084ab2b8b1532b2", "e6886871085226c3da1830830146846c", "bfd8eb01832d646a0a89c4deb46f8564",
			}}}},
			QualityDefinition: &pb.SelectedQualityDefinition{Type: "sqp-streaming", Qualities: []*pb.QualitySizeOverride{
				sizeOverride("WEBDL-1080p", 12.5, 25, 60), sizeOverride("WEBRip-1080p", 12.5, 25, 60), sizeOverride("Bluray-1080p", 25.2, 50.4, 80),
			}},
		},
		Series: &pb.ProfileKindSelection{
			QualityProfiles: []*pb.SelectedQualityProfile{{TrashId: "72dae194fc92bf828f32cde7744e51a1"}, {TrashId: "20e0fc959f1f1704bed501f23bdae76f"}},
			CustomFormatGroups: &pb.SelectedFormatGroups{Add: []*pb.AddedFormatGroup{
				{TrashId: "85fae4a2294965b75710ef2989c850eb", Select: []string{"218e93e5702f44a68ad9e3c6ba87d2f0", "43b3cf48cb385cd3eac608ee6bca7f09"}},
				{TrashId: "59c3af66780d08332fdc64e68297098f", Select: []string{
					"15a05bc7c1a36e2b57fd628f8977e2fc", "32b367365729d530ca1c124a0b180c64", "85c61753df5da1fb2aab6f2a47426b09", "6f808933a71bd9666531610cb8c059cc",
					"fbcb31d8dabd2a319072b84fc0b7249c", "9c11cd3f07101cdba90a2d81cf0e56b4", "e2315f990da2e2cbfc9fa5b7a6fcfe48", "23297a736ca77c0fc8e70f8edd7ee56c",
				}},
				{TrashId: "d920fd959d220306888f40b6f38e1578"},
			}},
			QualityDefinition: &pb.SelectedQualityDefinition{Type: "series", PreferredRatio: new(0.5)},
		},
	}
}

func sizeOverride(name string, minimum, preferred, maximum float64) *pb.QualitySizeOverride {
	limit := func(value float64) *pb.QualitySizeLimit {
		return &pb.QualitySizeLimit{Limit: &pb.QualitySizeLimit_Value{Value: value}}
	}
	return &pb.QualitySizeOverride{Name: name, Min: &minimum, Preferred: limit(preferred), Max: limit(maximum)}
}

func saveProfileSelection(t *testing.T, api armadarrv1connect.ProfileSyncServiceClient, selection *pb.ProfileSyncSettings, before *pb.GetSyncStatusResponse) *pb.GetSyncStatusResponse {
	t.Helper()
	if _, err := api.UpdateSyncSettings(t.Context(), &pb.UpdateSyncSettingsRequest{Settings: selection}); err != nil {
		t.Fatal(err)
	}
	return waitProfileRun(t, api, before.GetTask().GetFinishedAt().AsTime())
}

func readProfiles(t *testing.T, client armadarrv1connect.ProfileServiceClient, kind pb.ProfileMediaKind) map[string]*pb.QualityProfile {
	t.Helper()
	listed, err := client.ListQualityProfiles(t.Context(), &pb.ListQualityProfilesRequest{MediaKind: kind})
	if err != nil {
		t.Fatal(err)
	}
	profiles := make(map[string]*pb.QualityProfile)
	for _, summary := range listed.GetProfiles() {
		detail, err := client.GetQualityProfile(t.Context(), &pb.GetQualityProfileRequest{Id: summary.GetId()})
		if err != nil {
			t.Fatal(err)
		}
		profiles[summary.GetName()] = detail.GetProfile()
	}
	return profiles
}

func formatScores(profile *pb.QualityProfile) map[string]int32 {
	scores := make(map[string]int32)
	for _, format := range profile.GetFormats() {
		scores[format.GetName()] = format.GetScore()
	}
	return scores
}

func TestUnknownQualityProfileIsNotFound(t *testing.T) {
	_, app := startProfiles(t, dbtest.New(t), unavailableGuide)
	client := armadarrv1connect.NewProfileServiceClient(profileClient(app))
	for _, id := range []string{"malformed", "851f4c57-a24a-48f0-8d5a-95df8c69adec"} {
		if _, err := client.GetQualityProfile(t.Context(), &pb.GetQualityProfileRequest{Id: id}); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("GetQualityProfile(%s) = %v, want NotFound", id, err)
		}
	}
}
