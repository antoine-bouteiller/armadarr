package titlelabel

import (
	"maps"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func TestIssuesNameTheTitleTheyConcern(t *testing.T) {
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	_, err = pool.Exec(t.Context(), `
INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
VALUES ('movie','Movies',true,'[]','DVD',0,0,0,'movies'), ('series','Series',true,'[]','DVD',0,0,0,'series');
INSERT INTO movies(tmdb_id,title,clean_title,year,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
VALUES (1,'Dune','dune',2021,'','en','en','/movies/Dune (2021)','released',1,now());
INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,year,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
VALUES (2,2,'Show','show',2024,'','en','en','continuing','standard','/tv/Show',true,2,now());
INSERT INTO seasons VALUES (1,1,true);
INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
VALUES (1,'/tv/Show/Season 01/Show.S01E02E03.mkv',1,now(),'Bluray-1080p',1,now());
INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,media_file_id)
VALUES (1,1,1,11,'One','',NULL), (1,1,2,12,'Two','',1), (1,1,3,13,'Three','',1);
INSERT INTO issues(id,source,scope,subject,reason,params,first_seen_at) OVERRIDING SYSTEM VALUE VALUES
  (1,'library.refresh','movie/1','tmdb','tmdb_not_found','{}',now()),
  (2,'subtitles.search','series/1','/tv/Show/Season 01/Show.S01E02E03.fr.srt','missing_subtitle','{"media_file_id":"1"}',now()),
  (3,'transcoding.library','1','/tv/Show/Season 01/Show.S01E02E03.mkv','transcode_failed','{}',now()),
  (4,'library.scan','1/titles','/movies/Dune (2021)/notes.txt','unexpected_file','{}',now()),
  (5,'library.scan','1/titles','/movies/Dune (2021)','title_folder_missing','{}',now()),
  (6,'library.scan','1','/movies','root_folder_empty','{}',now()),
  (7,'library.scan','1/titles','/movies/Dune (2021) Extras/a.txt','unexpected_file','{}',now());`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := NewResolver(pool).Issues(t.Context(), []int32{1, 2, 3, 4, 5, 6, 7})
	if err != nil {
		t.Fatal(err)
	}
	want := map[int32]string{
		2: "Show (2024)",
		3: "Show (2024) S01E02–E03",
		4: "Dune (2021)",
		5: "Dune (2021)",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("titles = %v, want %v", got, want)
	}
}
