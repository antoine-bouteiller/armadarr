package subtitles

import (
	"reflect"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func TestOverviewListsOnlyOpenMissingIssuesIncludingDismissedOnes(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 601)
	suite.movie(t, 602)
	suite.exec(t, `INSERT INTO issues(source,scope,subject,reason,params,first_seen_at,dismissed_at)
 SELECT 'subtitles.search','movie/'||movie_id,regexp_replace(path,'\.mkv$','.'||l||'.srt'),'missing_subtitle',jsonb_build_object('language',l,'media_file_id',id::text,'tmdb_id','601'),now(),now() FROM media_files, unnest(array['fr','en']) l WHERE id=$1`, file.ID)
	suite.exec(t, `INSERT INTO series(id,tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at) OVERRIDING SYSTEM VALUE
 VALUES (7,600,123,'Show','show','','ja','en','ended','standard','/tv/Show',true,$1,now())`, suite.profile)
	suite.exec(t, `INSERT INTO seasons VALUES(7,1,true)`)
	expected := []MissingFile{{Kind: library.MediaMovie, TMDBID: 601, MediaFileID: file.ID, Title: "Film", Languages: []string{"en", "fr"}}}
	for episode := int32(1); episode <= 2; episode++ {
		id := suite.insert(t, `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,added_at) VALUES (7,'/tv/Show/'||$1::text||'.mkv',10,now(),'Unknown',1,now())`, decimal(episode))
		suite.exec(t, `INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at,media_file_id) VALUES(7,1,$1,$1,'Ep','',now(),$2)`, episode, id)
		suite.exec(t, `INSERT INTO issues(source,scope,subject,reason,params,first_seen_at) SELECT 'subtitles.search','series/7',regexp_replace(path,'\.mkv$','.en.srt'),'missing_subtitle',jsonb_build_object('language','en','media_file_id',id::text,'tmdb_id','600'),now() FROM media_files WHERE id=$1`, id)
		expected = append(expected, MissingFile{Kind: library.MediaSeries, TMDBID: 600, MediaFileID: id, Title: "Show", Languages: []string{"en"}, SeasonNumber: 1, EpisodeNumber: episode})
	}
	got, err := suite.ListMissing(t.Context())
	if err != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("overview = %+v, %v; want %+v", got, err, expected)
	}
	suite.sidecar(t, file, "en", "", text)
	suite.runJob(t)
	if got, err := suite.ListMissing(t.Context()); err != nil || len(got) != 3 || got[0].TMDBID != 602 || !reflect.DeepEqual(got[1:], expected[1:]) {
		t.Fatalf("after reconciliation: %+v, %v", got, err)
	}
}
