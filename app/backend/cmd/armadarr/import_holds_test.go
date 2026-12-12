package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	rpc "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func (server *importServer) movieHeld(t *testing.T, movie int32, offer string) {
	t.Helper()
	server.checkReservation(t, &pb.SearchRequest{Target: &pb.SearchRequest_MovieId{MovieId: movie}}, offer, "reserved", true)
}

func (server *importServer) episodeHeld(t *testing.T, episode int32, offer string, want bool) {
	t.Helper()
	server.checkReservation(t, &pb.SearchRequest{Target: &pb.SearchRequest_EpisodeId{EpisodeId: episode}}, offer, fmt.Sprintf("reserved (episode %d)", episode), want)
}

func (server *importServer) checkReservation(t *testing.T, target *pb.SearchRequest, title, reason string, want bool) {
	t.Helper()
	stream, err := rpc.NewGrabbingServiceClient(server.client).Search(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	var res *pb.SearchResults
	for res == nil {
		event, err := stream.Receive()
		if err != nil {
			t.Fatal(err)
		}
		res = event.GetResults()
	}
	for _, offer := range res.GetOffers() {
		if offer.GetReleaseTitle() == title && offer.GetMatchesTarget() {
			if slices.Contains(offer.GetReasons(), reason) != want {
				t.Fatalf("offer %q reasons=%v; want %q present=%v", title, offer.GetReasons(), reason, want)
			}
			return
		}
	}
	t.Fatalf("no matching offer %q: %v", title, res.GetOffers())
}

func TestImportWrongMovieOrYearRetainsMovieHolds(t *testing.T) {
	server := newImportServer(t, "movie")
	sundial, sunDir := server.movie(t, "Sundial", 123, "en")
	waypoint, wayDir := server.movie(t, "Waypoint", 124, "en")
	cases := []struct {
		hash, offer, wrong string
		id                 int32
	}{{testHash, "Sundial.2020.1080p.BluRay-GRP", "Waypoint.2020.1080p.BluRay-GRP.mp4", sundial}, {"bb000000000000000000000000000000000000bb", "Waypoint.2020.1080p.BluRay-GRP", "Waypoint.1990.1080p.BluRay-GRP.mp4", waypoint}}
	server.offerReleases(t, false, cases[0].offer, cases[1].offer)
	saved := map[string]string{}
	for _, tc := range cases {
		src := filepath.Join(server.downloads, tc.wrong)
		makeImportMP4(t, src)
		saved[src] = readImportFile(t, src)
		server.torrent(t, tc.hash, tc.offer, "movies", "uploading", tc.wrong)
	}
	server.enable(t)
	for _, tc := range cases {
		server.wait(t, "unmatched file "+tc.wrong, func() bool { return server.issue(t, tc.hash, tc.wrong, "unmatched_file") != nil })
		server.movieHeld(t, tc.id, tc.offer)
		if server.movieFile(t, tc.id) != nil || server.item(t, tc.hash).GetLink().GetImported() {
			t.Fatalf("mismatched file credited or catalogued: %s", tc.wrong)
		}
	}
	if len(server.issues(t)) != len(cases) || len(importInventory(t, sunDir))+len(importInventory(t, wayDir)) != 0 {
		t.Fatal("expected empty title folders and one issue per mismatched movie")
	}
	server.history(t)
	for path, content := range saved {
		if readImportFile(t, path) != content {
			t.Fatalf("changed mismatched source %s", path)
		}
	}
}

func TestImportInconclusivePackAddsRealEpisodeToHold(t *testing.T) {
	arm, release, attempts := gateImportEncoder(t)
	server := newImportServer(t, "series")
	server.show(t)
	other := filepath.Join(server.root, "Beacon")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	server.exec(`INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at,refreshed_at) SELECT 101,201,'Beacon','beacon','','en','en','ended','standard',$1,true,quality_profile_id,now(),now() FROM series WHERE id=1`, other)
	server.exec(`INSERT INTO seasons VALUES(2,1,true); INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at) VALUES(2,1,2,202,'Beacon Part Two','','2020-01-01')`)
	const pack = "Signal.S01E01.1080p.WEB-DL-NTb"
	const extra = "Signal.S01E04.1080p.WEB-DL-NTb"
	const mismatched = "Beacon.S01E02.1080p.WEB-DL-NTb.mp4"
	realName := extra + ".mkv"
	wrong := filepath.Join(server.downloads, mismatched)
	makeImportMP4(t, wrong)
	before := readImportFile(t, wrong)
	importFFmpeg(t, filepath.Join(server.downloads, realName), "-c:v", "libx264", "-c:a", "aac", "-metadata:s:a", "language=eng")
	server.offerReleases(t, false, pack, extra)
	server.torrent(t, testHash, pack, "tv", "uploading", mismatched)
	server.enable(t)
	server.wait(t, "unmatched other series", func() bool { return server.issue(t, testHash, mismatched, "unmatched_file") != nil })
	server.episodeHeld(t, 1, pack, true)
	server.episodeHeld(t, 4, extra, false)
	server.history(t)
	// Reinspect the same pack with the newly listed E04. Hold preparation open so
	// Grabbing can observe the added reservation before publication earns a credit.
	server.app.stop(t)
	arm()
	server.torrent(t, testHash, pack, "tv", "uploading", mismatched, realName)
	server.start(t)
	server.wait(t, "E04 waiting in real encoder", func() bool { return attempts() > 0 })
	server.episodeHeld(t, 4, extra, true)
	server.episodeHeld(t, 1, pack, true)
	server.history(t)
	if server.issue(t, testHash, mismatched, "unmatched_file") == nil {
		t.Fatal("other series no longer awaiting assignment")
	}
	release(false)
	server.wait(t, "E04 published", func() bool { return len(importInventory(t, filepath.Join(server.root, "Signal"))) == 1 })
	server.wait(t, "inconclusive coverage visible on Downloads", func() bool {
		return slices.Equal(server.item(t, testHash).GetLink().GetCoverage().GetSeries().GetEpisodeIds(), []int32{1, 4})
	})
	server.history(t, testHash+"/S1E4")
	server.episodeHeld(t, 4, extra, false)
	server.episodeHeld(t, 1, pack, true)
	if issues := server.issues(t); len(issues) != 1 || server.issue(t, testHash, mismatched, "unmatched_file") == nil || server.item(t, testHash).GetLink().GetImported() {
		t.Fatalf("expected only unresolved other-series issue: %v", issues)
	}
	if len(importInventory(t, other)) != 0 || readImportFile(t, wrong) != before {
		t.Fatal("other-series file was published or modified")
	}
}
