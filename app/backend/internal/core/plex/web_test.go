package plex

import (
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func TestWebURLNeedsSelectedServerAndRatingKey(t *testing.T) {
	domain := newDomain(t, "https://example.org")
	ctx := t.Context()
	_, err := domain.store.pool.Exec(ctx, `INSERT INTO quality_profiles (id,media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
 OVERRIDING SYSTEM VALUE VALUES (1,'movie','HD',true,'[]','DVD',0,0,0,'hd'), (2,'series','HD',true,'[]','DVD',0,0,0,'show');
 INSERT INTO movies (id,tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
 OVERRIDING SYSTEM VALUE VALUES (1,1,'Movie','movie','','en','en','/movies/Movie','released',1,now());
 INSERT INTO series (id,tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
 OVERRIDING SYSTEM VALUE VALUES (1,3,3,'Show','show','','en','en','continuing','standard','/tv/Show',true,2,now())`)
	must(t, err)
	must(t, domain.store.save(ctx, linked("http://plex")))
	_, err = domain.store.pool.Exec(ctx, `INSERT INTO plex_items (movie_id,path,scanned_at,checked_at,rating_key) VALUES (1,'/movies/Movie',now(),now(),'100');
 INSERT INTO plex_items (series_id,path,scanned_at,checked_at,rating_key) VALUES (1,'/tv/Show',now(),now(),'200')`)
	must(t, err)
	for _, tc := range []struct {
		kind library.MediaKind
		id   int32
		want string
	}{
		{library.MediaMovie, 1, "https://app.plex.tv/desktop/#!/server/first/details?key=%2Flibrary%2Fmetadata%2F100"},
		{library.MediaSeries, 1, "https://app.plex.tv/desktop/#!/server/first/details?key=%2Flibrary%2Fmetadata%2F200"},
	} {
		got, err := domain.WebURL(ctx, tc.kind, tc.id)
		must(t, err)
		if got != tc.want {
			t.Errorf("%s %d: got %q, want %q", tc.kind, tc.id, got, tc.want)
		}
	}
	unlinked := linked("http://plex")
	unlinked.Server, unlinked.User = nil, nil
	must(t, domain.store.save(ctx, unlinked))
	if got, err := domain.WebURL(ctx, library.MediaMovie, 1); err != nil || got != "" {
		t.Errorf("without a server: got %q, %v", got, err)
	}
}
