package library

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestMovieReadsUseUTCReleaseThresholdAndAllowKindCorrectProfileChanges(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	movieProfile := insertProfile(t, pool, "movie", "Movie")
	secondMovieProfile := insertProfile(t, pool, "movie", "New Movie")
	seriesProfile := insertProfile(t, pool, "series", "Series")
	// Local July 11 but UTC July 12; exact date counts as released.
	now := time.Date(2026, 7, 11, 21, 0, 0, 0, time.FixedZone("UTC-04", -4*3600))
	catalog := New(NewStore(pool), Dependencies{Now: func() time.Time { return now }})
	for i, tc := range []struct {
		name                         string
		threshold                    MinimumAvailability
		inCinemas, digital, physical any
		available                    bool
	}{
		{"announced with no dates", AvailabilityAnnounced, nil, nil, nil, true},
		{"cinema opening today", AvailabilityInCinemas, "2026-07-12", nil, nil, true},
		{"early physical release", AvailabilityInCinemas, "2026-07-13", "2026-07-14", "2026-07-12", true},
		{"earliest release today", AvailabilityReleased, "2026-07-13", "2026-07-12", "2026-07-14", true},
		{"dated future release overrides cinema fallback", AvailabilityReleased, "2026-04-13", nil, "2026-07-13", false},
		{"90 days after cinema", AvailabilityReleased, "2026-04-13", nil, nil, true},
		{"89 days after cinema", AvailabilityReleased, "2026-04-14", nil, nil, false},
		{"released with no dates", AvailabilityReleased, nil, nil, nil, false},
	} {
		id := insertMovie(t, pool, movieProfile, int32(i+1), fmt.Sprintf("/movies/%d", i+1))
		exec(t, pool, `UPDATE movies SET title=$2,in_cinemas_on=$3,digital_release_on=$4,physical_release_on=$5 WHERE id=$1`, id, tc.name, tc.inCinemas, tc.digital, tc.physical)
		if err := catalog.UpdateMovie(ctx, id, secondMovieProfile, tc.threshold, ""); err != nil {
			t.Fatal(err)
		}
		movie, err := catalog.GetMovie(ctx, id)
		if err != nil || movie.HasFile || movie.File != nil || movie.Available != tc.available || movie.Missing != tc.available || movie.QualityProfileID != secondMovieProfile {
			t.Fatalf("%s: movie = %+v, %v", tc.name, movie, err)
		}
	}
	movies, err := catalog.ListMovies(ctx)
	if err != nil || len(movies) != 8 {
		t.Fatalf("list movies: %+v, %v", movies, err)
	}
	missing := 0
	for _, movie := range movies {
		if movie.Missing {
			missing++
		}
	}
	if missing != 5 {
		t.Fatalf("missing movies = %d, want 5", missing)
	}
	if err := catalog.UpdateMovie(ctx, movies[0].ID, seriesProfile, AvailabilityReleased, ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("accepted series profile on movie: %v", err)
	}
	if _, err := catalog.GetMovie(ctx, -1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown movie: %v", err)
	}
}

func TestSeriesReadsFollowSelectionAndNewlyAiredEpisodes(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	movieProfile := insertProfile(t, pool, "movie", "Movie")
	newProfile := insertProfile(t, pool, "series", "New Series")
	now := refreshClock
	past := now.Add(-time.Hour)
	metadata := &lifecycleMetadata{series: make(map[int]SeriesMetadata)}
	provider := &lifecycleEpisodeSource{details: make(map[int]TVDBSeries), episodes: make(map[int][]EpisodeMetadata)}
	for id, title := range map[int]string{11: "Alpha", 12: "Beta", 13: "Gamma"} {
		metadata.series[id] = SeriesMetadata{TitleMetadata: TitleMetadata{Title: title, OriginalLanguage: "en"}, Status: SeriesContinuing, TVDBID: id}
		provider.details[id] = TVDBSeries{Seasons: []int{1, 2}}
		provider.episodes[id] = []EpisodeMetadata{{TVDBID: id*10 + 1, SeasonNumber: 1, Number: 1, AiredAt: &past}, {TVDBID: id*10 + 2, SeasonNumber: 2, Number: 1, AiredAt: &past}}
	}
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Episodes: provider, Prober: probeFunc(goodScanProbe), Now: func() time.Time { return now }})
	root := scanRootForTest(t, catalog, MediaSeries)
	add := func(tmdb, season int) int32 {
		t.Helper()
		id, err := catalog.Add(ctx, AddRequest{Kind: MediaSeries, TMDBID: tmdb, RootFolderID: root.ID, QualityProfileID: profile, Seasons: []int{season}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	alpha, beta, gamma := add(11, 2), add(12, 1), add(13, 1)
	writeScanFile(t, root.Path, "Alpha {tvdb-11}/Season 02/Alpha - S02E01.mkv")
	writeScanFile(t, root.Path, "Beta {tvdb-12}/Season 01/Beta - S01E01.mkv")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)

	if err := catalog.UpdateSeries(ctx, alpha, movieProfile, SeriesAnime, ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("accepted movie profile on series: %v", err)
	}
	if err := catalog.UpdateSeries(ctx, alpha, newProfile, SeriesAnime, ""); err != nil {
		t.Fatal(err)
	}
	refresh := func(id int32) {
		t.Helper()
		if err := catalog.RefreshTitle(ctx, MediaSeries, id); err != nil {
			t.Fatal(err)
		}
	}
	for tmdb, id := range map[int]int32{11: alpha, 12: beta} {
		provider.details[tmdb] = TVDBSeries{Seasons: []int{1, 2, 3}}
		provider.episodes[tmdb] = append(provider.episodes[tmdb], EpisodeMetadata{TVDBID: tmdb*10 + 3, SeasonNumber: 2, Number: 2})
		refresh(id)
	}
	get := func(id int32, want Availability) Series {
		t.Helper()
		series, err := catalog.GetSeries(ctx, id)
		if err != nil || series.Availability != want {
			t.Fatalf("series %d availability = %q, %v; want %q", id, series.Availability, err, want)
		}
		return series
	}
	alphaDetail, betaDetail := get(alpha, Available), get(beta, Available)
	if alphaDetail.SeriesType != SeriesAnime || alphaDetail.QualityProfileID != newProfile || len(alphaDetail.Seasons) != 3 || len(betaDetail.Seasons) != 3 || !alphaDetail.Seasons[2].Selected || betaDetail.Seasons[2].Selected || alphaDetail.Seasons[1].Episodes[1].Missing {
		t.Fatalf("refresh lost operator settings, episode chronology or selection: A=%+v B=%+v", alphaDetail, betaDetail)
	}
	if got := alphaDetail.Seasons[1].Episodes[0].File; got == nil || got.Snapshot == nil || got.Snapshot.Container != "matroska" || filepath.Base(got.Path) != "Alpha - S02E01.mkv" {
		t.Fatalf("series episode file read = %+v", got)
	}
	for tmdb, id := range map[int]int32{11: alpha, 12: beta} {
		provider.episodes[tmdb][2].AiredAt = &now
		refresh(id)
	}
	alphaDetail, betaDetail = get(alpha, Partial), get(beta, Available)
	if !alphaDetail.Seasons[1].Episodes[1].Missing || betaDetail.Seasons[1].Episodes[1].Missing {
		t.Fatal("aired episode should be Missing only in a selected season")
	}
	add(12, 3)
	betaDetail = get(beta, Available)
	if betaDetail.Seasons[2].Availability != Upcoming || !betaDetail.Seasons[2].Selected {
		t.Fatalf("empty season not upcoming: %+v", betaDetail.Seasons[2])
	}
	provider.episodes[12] = append(provider.episodes[12], EpisodeMetadata{TVDBID: 124, SeasonNumber: 3, Number: 1, AiredAt: &past})
	refresh(beta)
	betaDetail = get(beta, Partial)
	if betaDetail.Seasons[2].Availability != Missing || !betaDetail.Seasons[2].Episodes[0].Missing {
		t.Fatalf("new episode in selected season not Missing: %+v", betaDetail.Seasons[2])
	}
	get(gamma, Missing)
	rows, err := catalog.ListSeries(ctx)
	if err != nil || len(rows) != 3 || rows[0].ID != alpha || rows[0].Availability != Partial || rows[1].ID != beta || rows[1].Availability != Partial || rows[2].ID != gamma || rows[2].Availability != Missing {
		t.Fatalf("series summaries = %+v, %v", rows, err)
	}
}

func TestEndedSeriesWithoutAiredSelectedEpisodesIsAvailable(t *testing.T) {
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	continuing := insertSeries(t, pool, profile, 1, "/series/continuing")
	ended := insertSeries(t, pool, profile, 2, "/series/ended")
	exec(t, pool, `UPDATE series SET status = 'ended' WHERE id = $1`, ended)
	catalog := New(NewStore(pool), Dependencies{Now: func() time.Time { return refreshClock }})
	rows, err := catalog.ListSeries(t.Context())
	if err != nil || len(rows) != 2 {
		t.Fatalf("series summaries = %+v, %v", rows, err)
	}
	for _, row := range rows {
		if want := map[int32]Availability{continuing: Upcoming, ended: Available}[row.ID]; row.Availability != want {
			t.Fatalf("series %d availability = %q, want %q", row.ID, row.Availability, want)
		}
	}
}
