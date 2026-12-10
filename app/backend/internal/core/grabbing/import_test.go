package grabbing

import (
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestImportRechecksStoredEpisodeQualityWithoutReapplyingGrabEligibility(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	title := library.Title{OriginalLanguage: "de"}
	err = pool.QueryRow(ctx, `INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id) VALUES ('series','Web',true,'[{"name":"WEBDL-1080p","allowed":true},{"name":"HDTV-720p","allowed":true}]','WEBDL-1080p',100,100,1,'web') RETURNING id`).Scan(&title.QualityProfileID)
	if err != nil {
		t.Fatal(err)
	}
	const name = "Show.S01E01.720p.HDTV.x264-GRP"
	release := ParseRelease(name, library.MediaSeries)
	existing := &library.MediaFile{ID: 11, Path: "/shows/Show/Show.S01E01.avi", Quality: "WEBDL-1080p", QualityRevision: 1}
	for _, tc := range []struct {
		current *library.MediaFile
		want    bool
	}{{existing, false}, {nil, true}} {
		got, _, err := AssessImport(ctx, pool, title, release, name, 12345, tc.current)
		if err != nil || got != tc.want {
			t.Fatalf("AssessImport(current=%v) = %t, %v; want %t", tc.current, got, err, tc.want)
		}
	}
}
