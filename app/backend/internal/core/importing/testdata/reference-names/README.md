# Radarr and Sonarr reference names

[`names.json`](names.json) records names from **successful, on-disk imports** by Radarr and Sonarr, not the sample-name endpoint or an Armadarr renderer. `movie.fileNames` is relative to the existing movie folder. `episodes.<type>.relativePaths` is relative to the existing series folder. `season.default` records the directory component Sonarr actually created for each series type with the one pinned season template.

| Reference | Version reported by `GET /api/v3/system/status` | LinuxServer image digest                                                                             |
| --------- | ----------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| Radarr    | `5.28.0.10274`                                  | `ghcr.io/linuxserver/radarr@sha256:c984533510abe0219a70e80d15bd0d212b7df21baa0913759c4ce6cc9092240b` |
| Sonarr    | `4.0.16.2944`                                   | `ghcr.io/linuxserver/sonarr@sha256:21c1c3d52248589bb064f5adafec18cad45812d7a01d317472955eef051e619b` |

Guide: `TRaSH-Guides/Guides` at `1a8f42d7ebc5e6e11a6fd0fb60470bb7bcf78906`. Both files downloaded from that pin matched the bytes in `app/backend/cmd/armadarr/testdata/trash-guide.tar.gz` under `Guides-master/docs/json/` (`cmp` exit 0):

| Path relative to `docs/json/`      | SHA-256                                                            |
| ---------------------------------- | ------------------------------------------------------------------ |
| `radarr/naming/radarr-naming.json` | `40a0c853a545e6f7914c9cf69fbeb9ede085059e6cff6f8076c070fc2fdb1214` |
| `sonarr/naming/sonarr-naming.json` | `e52c854e24bcf907bc00bf3388cf6134ca08751ae955254895d1767b3bf13177` |

The capture covered all **17** Radarr `file` keys, all **6** Sonarr `episodes` keys (3 standard, 2 daily, 1 anime), and the single Sonarr `season` key (3 observed directories). For each of the 23 file rows the settings PUT returned HTTP 202 and its GET read back the exact template. Candidate GET, command POST, command GET and file GET returned 200, 201, 200 and 200 respectively. All commands finished `completed` / `successful`, each reporting `Manually imported 1 files`. Each API `relativePath` matched a file on disk whose SHA-256 matched the AAC output, and the intake copy still existed. Capture and pinned-key coverage checks exited 0. A fresh replay with the volume setup below matched all 23 file names and 3 season directories again (exit 0).

Radarr matched both DTS release-title custom formats, but only `Fixture Match` was enabled for renaming. Its file API reported `Directors Cut`, quality `Bluray-1080p` revision `2`, and AAC 5.1. Sonarr reported `WEBDL-1080p` revision `1` and AAC 5.1 for all three types. The 20 templates containing audio MediaInfo use AAC, not DTS. The other 3 are `{Original Title}`: they keep `DTS` literally from the release stem but still have AAC audio and an `.mp4` extension. The anime name contains `027` from absolute episode 27. The English-only audio did not add an audio-language suffix.

## Reproduce in disposable instances

Use Docker, host `sqlite3`, `jq`, FFmpeg with DTS and AAC encoders, and FFprobe. The reference run used Docker Engine 29.8.2 (OrbStack), SQLite 3.50.6 and FFmpeg/FFprobe 9.0.2. No external metadata, indexer, or download client is needed. Run from the repo root in Bash and keep the same shell for the setup and probes. The capture used temporary bind mounts; the replay below keeps the live databases in isolated Docker volumes because Sonarr intermittently failed to reopen its SQLite database on an OrbStack host bind (`CantOpen`, code 14).

```bash
set -euo pipefail
fixture=app/backend/internal/core/importing/testdata/reference-names/names.json
w=$(mktemp -d "${TMPDIR:-/tmp}/armadarr-reference.XXXXXX")
name=$(basename "$w")
cleanup() {
  for app in radarr sonarr; do
    docker rm -f "$name-$app" "$name-$app-seed" >/dev/null 2>&1 || true
    docker volume rm "$name-$app-config" >/dev/null 2>&1 || true
  done
  rm -rf -- "$w"
}
trap cleanup EXIT
mkdir -p "$w"/{radarr,sonarr}/{config,data/incoming}
image() {
  case $1 in
    radarr) echo ghcr.io/linuxserver/radarr@sha256:c984533510abe0219a70e80d15bd0d212b7df21baa0913759c4ce6cc9092240b ;;
    sonarr) echo ghcr.io/linuxserver/sonarr@sha256:21c1c3d52248589bb064f5adafec18cad45812d7a01d317472955eef051e619b ;;
  esac
}
start() {
  local app=$1
  docker run -d --rm --name "$name-$app" --network none \
    --mount "type=volume,source=$name-$app-config,target=/config" \
    --mount "type=bind,source=$w/$app/data,target=/data" \
    -e "PUID=$(id -u)" -e "PGID=$(id -g)" -e TZ=UTC "$(image "$app")"
}
seed() {
  local app=$1
  shift
  docker run --rm --name "$name-$app-seed" --network none \
    --mount "type=volume,source=$name-$app-config,target=/config" \
    --mount "type=bind,source=$w/$app/config,target=/seed" \
    --entrypoint /bin/sh "$(image "$app")" -eu -c "$1" sh "$app.db"
}
api() {
  local app=$1 port=$2 path=$3
  shift 3
  docker exec -i "$name-$app" sh -c '
    port=$1 path=$2; shift 2
    key=$(sed -n "s/.*<ApiKey>\(.*\)<\/ApiKey>.*/\1/p" /config/config.xml)
    curl -fsS -H "X-Api-Key: $key" -H "Content-Type: application/json" \
      "http://127.0.0.1:$port/api/v3/$path" "$@"
  ' sh "$port" "$path" "$@"
}
radarr() { api radarr 7878 "$@"; }
sonarr() { api sonarr 8989 "$@"; }
for app in radarr sonarr; do
  tar -xOzf app/backend/cmd/armadarr/testdata/trash-guide.tar.gz \
    "Guides-master/docs/json/$app/naming/$app-naming.json" > "$w/$app-guide.json"
  start "$app"
  for _ in {1..45}; do "$app" system/status >/dev/null 2>&1 && break; sleep 1; done
  "$app" system/status | jq -er .version
  docker stop -t 20 "$name-$app"
  seed "$app" 'cp "/config/$1" /seed/; if [ -f "/config/$1-wal" ]; then cp "/config/$1-wal" /seed/; fi'
done
```

Seed only catalog metadata in the fresh, stopped databases, as below. No file, MediaInfo, template, or expected-name rows are seeded. The fictitious two-minute catalog runtimes let the 75-second videos pass sample detection. All four title folder paths are created before import; Sonarr has season folders enabled for all three series.

```bash
sqlite3 -bail "$w/radarr/config/radarr.db" <<'SQL'
PRAGMA journal_mode=DELETE;
INSERT INTO MovieMetadata (Id,TmdbId,ImdbId,Images,Genres,Title,SortTitle,CleanTitle,OriginalTitle,CleanOriginalTitle,OriginalLanguage,Status,Runtime,Year,Ratings,Recommendations)
VALUES (1,990001,'tt9900001','[]','[]','Reference Feature','reference feature','referencefeature','Reference Feature','referencefeature',1,3,2,2020,'{}','[]');
INSERT INTO Movies (Id,Path,Monitored,QualityProfileId,Added,Tags,MovieFileId,MinimumAvailability,MovieMetadataId)
VALUES (1,'/data/movies/Reference Feature (2020)',1,1,'2024-04-01T00:00:00Z','[]',0,0,1);
SQL
sqlite3 -bail "$w/sonarr/config/sonarr.db" <<'SQL'
PRAGMA journal_mode=DELETE;
INSERT INTO Series (Id,TvdbId,TvRageId,ImdbId,Title,TitleSlug,CleanTitle,Status,Images,Path,Monitored,SeasonFolder,Runtime,SeriesType,UseSceneNumbering,Year,Seasons,Actors,Ratings,Genres,SortTitle,QualityProfileId,Tags,Added,TvMazeId,OriginalLanguage)
VALUES
(1,990002,0,'tt9900002','Reference Station','reference-station','referencestation',1,'[]','/data/series/Reference Station (2021)',1,1,2,0,0,2021,'[{"seasonNumber":2,"monitored":true}]','[]','{}','[]','reference station',1,'[]','2024-04-01T00:00:00Z',0,1),
(2,990003,0,'tt9900003','Reference Desk','reference-desk','referencedesk',1,'[]','/data/series/Reference Desk (2022)',1,1,2,1,0,2022,'[{"seasonNumber":2024,"monitored":true}]','[]','{}','[]','reference desk',1,'[]','2024-04-01T00:00:00Z',0,1),
(3,990004,0,'tt9900004','Reference Orbit','reference-orbit','referenceorbit',1,'[]','/data/series/Reference Orbit (2023)',1,1,2,2,0,2023,'[{"seasonNumber":1,"monitored":true}]','[]','{}','[]','reference orbit',1,'[]','2024-04-01T00:00:00Z',0,1);
INSERT INTO Episodes (Id,SeriesId,SeasonNumber,EpisodeNumber,Title,EpisodeFileId,AbsoluteEpisodeNumber,Monitored,AirDateUtc,AirDate,Ratings,Images,UnverifiedSceneNumbering,TvdbId,Runtime)
VALUES
(1,1,2,3,'Signal: The Last Relay',0,NULL,1,'2022-02-03T00:00:00Z','2022-02-03','{}','[]',0,990005,2),
(2,2,2024,21,'Morning Brief',0,NULL,1,'2024-03-14T00:00:00Z','2024-03-14','{}','[]',0,990006,2),
(3,3,1,7,'A Place Among Stars',0,27,1,'2023-05-07T00:00:00Z','2023-05-07','{}','[]',0,990007,2);
SQL

ffmpeg -hide_banner -loglevel error -nostdin \
  -f lavfi -i 'color=c=black:s=1920x1080:r=24000/1001' \
  -f lavfi -i 'anullsrc=r=48000:cl=5.1' -t 75 -map 0:v -map 1:a \
  -c:v libx264 -preset ultrafast -pix_fmt yuv420p -c:a dca -strict -2 -b:a 768k \
  -metadata:s:a:0 language=eng "$w/source.mkv"
ffmpeg -hide_banner -loglevel error -nostdin -i "$w/source.mkv" \
  -map 0:v -map 0:a -c:v copy -c:a aac -b:a 384k \
  -metadata:s:a:0 language=eng "$w/output.mp4"
for media in source.mkv output.mp4; do
  ffprobe -v error -select_streams a:0 -show_entries stream=codec_name,channels:stream_tags=language \
    -of json "$w/$media"
done

for app in radarr sonarr; do
  test "$(sqlite3 "$w/$app/config/$app.db" 'PRAGMA quick_check;')" = ok
  seed "$app" 'cat "/seed/$1" > "/config/$1"; rm -f "/config/$1-wal" "/config/$1-shm"'
  case $app in radarr) filter='.movie';; sonarr) filter='.episodes[]';; esac
  jq -c "$filter | {path: .catalog.path, name: .release.incomingFileName}" "$fixture" |
    while IFS= read -r row; do
      mkdir -p "$w/$app$(jq -er .path <<< "$row")"
      cp "$w/output.mp4" "$w/$app/data/incoming/$(jq -er .name <<< "$row")"
    done
  start "$app"
  for _ in {1..45}; do "$app" system/status >/dev/null 2>&1 && break; sleep 1; done
  "$app" system/status | jq -er .version
done

for cf in 'Fixture Match:true' 'Fixture Hidden:false'; do
  jq -n --arg name "${cf%:*}" --argjson enabled "${cf#*:}" '{
    name:$name,includeCustomFormatWhenRenaming:$enabled,specifications:[{
      name:"Release contains DTS",implementation:"ReleaseTitleSpecification",
      negate:false,required:true,fields:[{name:"value",value:"\\bDTS\\b"}]
    }]
  }' | radarr customformat -X POST --data-binary @-
done
```

For each key, install its exact guide template and import into an empty movie or episode file slot. Preserve all unrelated fields from `GET config/naming`: the defaults used were illegal-character replacement enabled, Radarr smart colon replacement and Sonarr colon replacement `4` (`smart`). The Sonarr PUT must also set `seasonFolderFormat` from `season.default`. For example, using the first movie key:

```bash
radarr config/naming | jq --slurpfile g "$w/radarr-guide.json" \
  '.renameMovies=true | .standardMovieFormat=$g[0].file.standard' |
  radarr config/naming/1 -X PUT --data-binary @-
radarr 'manualimport?folder=%2Fdata%2Fincoming&filterExistingFiles=false' |
  jq -e 'if all(.[]; .rejections == []) then {
    name:"ManualImport",importMode:"copy",
    files:[.[]|{path,folderName,movieId:.movie.id,quality,languages,releaseGroup,indexerFlags}]
  } else error("rejected candidate") end' |
  radarr command -X POST --data-binary @-
# Poll `radarr command/<id>` until status=completed and result=successful.
radarr 'moviefile?movieId=1' | jq -r '.[].relativePath'
```

Repeat with all `.file` entries. For Sonarr, enable `renameEpisodes` and set `standardEpisodeFormat`, `dailyEpisodeFormat`, and `animeEpisodeFormat` to the `default` entries first, then vary the relevant one per key. Select the `manualimport` candidate by `.series.id` (`1` standard, `2` daily, `3` anime); for `files[]` use `{path,folderName,seriesId:.series.id,episodeIds:[.episodes[].id],quality,languages,releaseGroup,indexerFlags,releaseType}`. Read `episodefile?seriesId=<id>` after command completion. Compare all `relativePath` values exactly to the fixture, then compare the listed file's bytes at `"$w/$app" + .path` to `"$w/output.mp4"`. To reset a slot between keys, `DELETE moviefile/<id>` or `DELETE episodefile/<id>` using the returned **file** ID, and verify the file list is empty. Leave the intake unchanged. In particular, import anew for `{Original Title}`: renaming a previously named file without a stored scene title is not an equivalent input.
