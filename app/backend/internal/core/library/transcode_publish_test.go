package library

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func TestFinishTranscodeReplacesOnlyOwnedSidecarGeneration(t *testing.T) {
	for _, scenario := range []string{"matches", "missing identity", "same stat different inode", "untracked"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, pool := t.Context(), newPool(t)
			catalog := New(NewStore(pool), Dependencies{})
			root := scanRootForTest(t, catalog, MediaMovie)
			source := writeScanFile(t, root.Path, "Film/video.mkv")
			movie := insertMovie(t, pool, insertProfile(t, pool, "movie", "Movies"), 1, filepath.Dir(source))
			info, err := os.Stat(source)
			if err != nil {
				t.Fatal(err)
			}
			exec(t, pool, `INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at,media_info) VALUES($1,$2,$3,$4,'Unknown',1,now(),'{}')`, movie, source, info.Size(), info.ModTime().Truncate(time.Microsecond))
			files, err := catalog.TranscodeCandidates(ctx)
			if err != nil || len(files) != 1 {
				t.Fatalf("candidates=%v err=%v", files, err)
			}
			candidate := files[0]
			const sidecar = "video.en.srt"
			dir := filepath.Dir(source)
			target := filepath.Join(dir, sidecar)
			if err := os.WriteFile(target, []byte("old subtitle"), 0o600); err != nil {
				t.Fatal(err)
			}
			old, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			var rowID int32
			if scenario != "untracked" {
				identity := IdentifyFile(old)
				device, inode := subtitleCatalogBits(identity.Device), subtitleCatalogBits(identity.Inode)
				if scenario == "missing identity" {
					device, inode = nil, nil
				}
				if err := pool.QueryRow(ctx, `INSERT INTO subtitle_files(media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at,device,inode)
VALUES($1,$2,'en',false,false,'external',$3,$4,now(),$5,$6) RETURNING id`, candidate.ID, target, old.Size(), old.ModTime().Truncate(time.Microsecond), device, inode).Scan(&rowID); err != nil {
					t.Fatal(err)
				}
				if scenario == "matches" {
					exec(t, pool, `UPDATE subtitle_files SET origin='provider',provider='opensubtitlescom',provider_subtitle_id='old-key',verdict='invalid' WHERE id=$1`, rowID)
				}
			}
			if scenario == "same stat different inode" {
				replacement := filepath.Join(dir, "replacement")
				if err := os.WriteFile(replacement, []byte("new occupant"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(replacement, old.ModTime(), old.ModTime()); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(replacement, target); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			operation, err := catalog.BeginPublication(ctx, root.ID, candidate.TitleDir())
			if err != nil {
				t.Fatal(err)
			}
			const mp4 = "video.mp4"
			if err := operation.Stage().WriteFile(mp4, []byte("new video"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := operation.Stage().WriteFile(sidecar, []byte("extracted subtitle"), 0o600); err != nil {
				t.Fatal(err)
			}
			publishErr := operation.FinishTranscode(ctx, candidate, mp4, ffprobe.Snapshot{}, []string{sidecar})
			installed, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			if scenario != "matches" {
				if publishErr == nil || !os.SameFile(before, installed) {
					t.Fatalf("unowned destination was replaced: %v", publishErr)
				}
				if _, err := os.Stat(source); err != nil {
					t.Fatalf("rewrite must preserve source: %v", err)
				}
				if _, err := os.Stat(filepath.Join(dir, mp4)); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("unexpected MP4 after publication failure: %v", err)
				}
				return
			}
			if publishErr != nil || os.SameFile(before, installed) {
				t.Fatalf("matching destination was not replaced: %v", publishErr)
			}
			var saved bool
			identity := IdentifyFile(installed)
			if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM subtitle_files WHERE id=$1 AND media_file_id=$2 AND path=$3 AND origin='extracted'
AND device=$4 AND inode=$5 AND size_bytes=$6 AND modified_at=$7 AND provider IS NULL AND provider_subtitle_id IS NULL AND verdict IS NULL)`, rowID,
				candidate.ID, target, subtitleCatalogBits(identity.Device), subtitleCatalogBits(identity.Inode), identity.SizeBytes, installed.ModTime().Truncate(time.Microsecond)).Scan(&saved); err != nil || !saved {
				t.Fatalf("installed identity or cleared provider verdict not saved: %t, %v", saved, err)
			}
		})
	}
}
