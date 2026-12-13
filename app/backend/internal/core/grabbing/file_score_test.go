package grabbing

import (
	"maps"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestFileScoresPreferSceneNameOverFilename(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	title := library.Title{OriginalLanguage: "en"}
	err = pool.QueryRow(ctx, `WITH profile AS (
			INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
			VALUES ('movie','Web',true,'[{"name":"WEBDL-1080p","allowed":true}]','WEBDL-1080p',0,100,1,'web') RETURNING id),
		formats AS (
			INSERT INTO custom_formats(media_kind,name,include_in_rename,specifications,trash_id)
			VALUES ('movie','Atmos',false,'[{"implementation":"ReleaseTitleSpecification","fields":{"value":"atmos"}}]','atmos'),
			       ('movie','Bad group',false,'[{"implementation":"ReleaseGroupSpecification","fields":{"value":"^bad$"}}]','bad')
			RETURNING id, trash_id),
		scores AS (
			INSERT INTO quality_profile_scores SELECT profile.id, formats.id, CASE formats.trash_id WHEN 'bad' THEN -25 ELSE 30 END FROM profile, formats)
		SELECT id FROM profile`).Scan(&title.QualityProfileID)
	if err != nil {
		t.Fatal(err)
	}
	scene, group := "Film.2026.1080p.WEB-DL.Atmos-BAD", "BAD"
	files := []*library.MediaFile{
		{ID: 1, Path: "/movies/Film (2026)/Film.2026.1080p.WEB-DL-GRP.mkv", Quality: "WEBDL-1080p", QualityRevision: 1, SceneName: &scene, ReleaseGroup: &group},
		{ID: 2, Path: "/movies/Film (2026)/Film.2026.1080p.WEB-DL.Atmos-GRP.mkv", Quality: "WEBDL-1080p", QualityRevision: 1},
	}
	scores, err := New(pool, nil, nil, nil, nil).FileScores(ctx, title, library.MediaMovie, files)
	got := make(map[int32]int64, len(scores))
	for id, score := range scores {
		got[id] = score.Value
	}
	if want := map[int32]int64{1: 5, 2: 30}; err != nil || !maps.Equal(got, want) {
		t.Fatalf("FileScores = %v, %v; want %v", got, err, want)
	}
	if formats := scores[1].MatchedFormats; len(formats) != 2 || formats[0].Name == formats[1].Name {
		t.Fatalf("file 1 matched formats = %v, want Atmos and Bad group", formats)
	}
}
