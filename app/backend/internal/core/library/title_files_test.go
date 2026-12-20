package library

import (
	"testing"
	"time"
)

func TestListTitleFilesReturnsCatalogInventory(t *testing.T) {
	ctx, pool := t.Context(), newPool(t)
	catalog := New(NewStore(pool), Dependencies{})
	movieProfile := insertProfile(t, pool, "movie", "Movie")
	movie := insertMovie(t, pool, movieProfile, 101, "/movies/Film")
	empty := insertMovie(t, pool, movieProfile, 102, "/movies/Empty")
	show := insertSeries(t, pool, insertProfile(t, pool, "series", "Series"), 201, "/shows/Show")
	exec(t, pool, `UPDATE movies SET original_language = 'fr', original_language_override = 'es' WHERE id = $1`, movie)
	exec(t, pool, `UPDATE series SET tvdb_id = 301, original_language = 'de' WHERE id = $1`, show)
	modified := time.Date(2026, 1, 2, 3, 4, 5, 6789000, time.UTC)
	added := modified.Add(time.Hour)
	latestSidecar := added.Add(2 * time.Hour)
	type titleKey struct {
		kind MediaKind
		id   int32
	}
	movieKey, showKey := titleKey{MediaMovie, movie}, titleKey{MediaSeries, show}
	type fileKey struct {
		owner titleKey
		path  string
	}
	wantFiles := make(map[fileKey]TitleFile)
	for _, seed := range []struct {
		owner titleKey
		path  string
		size  int64
	}{
		{movieKey, "/movies/Film/film.mkv", 123},
		{showKey, "/shows/Show/Season 01/episode 1-2.mkv", 345},
		{showKey, "/shows/Show/Season 01/episode 3.mkv", 456},
	} {
		var movieID, seriesID *int32
		if seed.owner.kind == MediaMovie {
			movieID = &seed.owner.id
		} else {
			seriesID = &seed.owner.id
		}
		file := TitleFile{Path: seed.path, SizeBytes: seed.size, AddedAt: added, ModifiedAt: modified}
		if err := pool.QueryRow(ctx, `INSERT INTO media_files(movie_id,series_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
VALUES($1,$2,$3,$4,$5,'Unknown',1,$6) RETURNING id`, movieID, seriesID, seed.path, seed.size, modified, added).Scan(&file.ID); err != nil {
			t.Fatal(err)
		}
		if seed.owner == movieKey {
			exec(t, pool, `INSERT INTO subtitle_files(media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at)
VALUES($1,'/movies/Film/film.en.srt','en',false,false,'external',1,$2,$3),
      ($1,'/movies/Film/film.es.srt','es',false,false,'external',1,$3,$4)`, file.ID, modified, latestSidecar, added.Add(time.Hour))
			file.SidecarAddedAt = latestSidecar
		}
		wantFiles[fileKey{seed.owner, seed.path}] = file
	}

	got, err := catalog.ListTitleFiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantTitles := map[titleKey]struct {
		tmdb, tvdb int32
		lang, path string
		files      int
	}{
		movieKey:            {101, 0, "es", "/movies/Film", 1},
		{MediaMovie, empty}: {102, 0, "en", "/movies/Empty", 0},
		showKey:             {201, 301, "de", "/shows/Show", 2},
	}
	for _, title := range got {
		key := titleKey{title.Kind, title.ID}
		want, ok := wantTitles[key]
		if !ok || title.TMDBID != want.tmdb || title.TVDBID != want.tvdb || title.OriginalLanguage != want.lang || title.Path != want.path || len(title.Files) != want.files {
			t.Fatalf("title = %+v, want %+v", title, want)
		}
		delete(wantTitles, key)
		for _, file := range title.Files {
			ref := fileKey{key, file.Path}
			want, ok := wantFiles[ref]
			if !ok || file.ID != want.ID || file.SizeBytes != want.SizeBytes || !file.ModifiedAt.Equal(want.ModifiedAt) ||
				!file.AddedAt.Equal(want.AddedAt) || !file.SidecarAddedAt.Equal(want.SidecarAddedAt) {
				t.Fatalf("file = %+v, want %+v", file, want)
			}
			delete(wantFiles, ref)
		}
	}
	if len(wantTitles) != 0 || len(wantFiles) != 0 {
		t.Fatalf("missing titles: %v, files: %v", wantTitles, wantFiles)
	}
}
