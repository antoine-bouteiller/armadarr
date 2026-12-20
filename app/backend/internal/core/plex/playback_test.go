package plex

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

const (
	playbackM          = "/playback/movies/Matin (2020) {tmdb-73101}"
	playbackH          = "/playback/movies/Harbor (2021) {tmdb-73102}"
	playbackMKV        = playbackM + "/Matin.mkv"
	playbackMP4        = playbackM + "/Matin.mp4"
	playbackHarbor     = playbackH + "/Harbor.mkv"
	playbackSections   = "owner GET /library/sections"
	playbackMovies     = "owner GET /library/sections/31/all?includeGuids=1"
	playbackAccount    = "playback-account-token"
	playbackSecretEcho = "playback-secret-from-Plex-response"
)

// The fixture represents Plex, not the rules: it echoes accepted preferences and
// serves different stream selections for the owner and the selected viewer.
type playbackItem struct {
	key, kind, guid, override string
	part                      int
	file, owner, viewer       string // stream lists are JSON without their surrounding array
}

type playbackFixture struct {
	t       *testing.T
	d       *Domain
	catalog *library.Library
	now     time.Time

	mu          sync.Mutex
	calls       []string
	items       []playbackItem
	refuseWrite bool
	failRefresh int
}

func newPlayback(t *testing.T, viewer bool) *playbackFixture {
	t.Helper()
	fixture := &playbackFixture{t: t, now: time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC), items: []playbackItem{
		{key: "3100", kind: "movie", guid: "tmdb://73101", part: 4100, file: playbackMKV, owner: `{"id":11,"streamType":2,"languageCode":"fra","selected":true}`},
		{key: "3200", kind: "movie", guid: "tmdb://73102", part: 4200, file: playbackHarbor, owner: `{"id":21,"streamType":2,"languageCode":"eng","selected":true}`},
	}}
	account := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("playback job called plex.tv")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(account.Close)
	server := httptest.NewServer(http.HandlerFunc(fixture.serve))
	t.Cleanup(server.Close)
	fixture.d = newDomain(t, account.URL)
	fixture.d.now = func() time.Time { return fixture.now }
	cfg := linked(server.URL)
	cfg.AccountToken = playbackAccount
	if viewer {
		cfg.User.UUID = "playback-viewer"
		cfg.User.Token = "U"
	}
	must(t, fixture.d.store.save(t.Context(), cfg))
	fixture.catalog = library.New(library.NewStore(fixture.d.store.pool), library.Dependencies{})
	fixture.languages("fr", "en")
	fixture.exec(`INSERT INTO quality_profiles (id,media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		OVERRIDING SYSTEM VALUE VALUES (301,'movie','Playback HD',true,'[]','DVD',0,0,0,'playback-movie');
		INSERT INTO movies (id,tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		OVERRIDING SYSTEM VALUE VALUES
		(311,73101,'Matin','matin','','fr','en','` + playbackM + `','released',301,'2026-01-05T09:50:00Z'),
		(312,73102,'Harbor','harbor','','en','en','` + playbackH + `','released',301,'2026-01-05T09:50:00Z');
		INSERT INTO media_files (id,movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at) OVERRIDING SYSTEM VALUE VALUES
		(321,311,'` + playbackMKV + `',50,'2026-01-05T09:50:00Z','DVD',1,'2026-01-05T09:50:00Z'),
		(322,312,'` + playbackHarbor + `',60,'2026-01-05T09:50:00Z','DVD',1,'2026-01-05T09:50:00Z');
		INSERT INTO plex_items (movie_id,path,scanned_at)
		SELECT id,path,'2026-01-05T09:58:00Z' FROM movies WHERE id IN (311,312)`)
	return fixture
}

func (fixture *playbackFixture) exec(query string, args ...any) {
	fixture.t.Helper()
	_, err := fixture.d.store.pool.Exec(fixture.t.Context(), query, args...)
	must(fixture.t, err)
}

func (fixture *playbackFixture) languages(native, foreign string) {
	fixture.t.Helper()
	must(fixture.t, fixture.catalog.UpdateLanguages(fixture.t.Context(), library.Languages{Native: native, Foreign: foreign}))
}

func (fixture *playbackFixture) change(f func()) {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	f()
}

func (fixture *playbackFixture) serve(w http.ResponseWriter, r *http.Request) {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	who := "invalid-token"
	tokens := r.Header.Values("X-Plex-Token")
	switch {
	case slices.Equal(tokens, []string{"S"}):
		who = "owner"
	case slices.Equal(tokens, []string{"U"}):
		who = "viewer"
	}
	query := r.URL.Query()
	for key, values := range query {
		if strings.EqualFold(key, "X-Plex-Token") || slices.Contains(values, playbackAccount) {
			fixture.t.Error("Plex credential in URL query")
			delete(query, key)
		}
	}
	if strings.Contains(r.URL.Path, playbackAccount) {
		fixture.t.Error("Plex credential in URL path")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	call := who + " " + r.Method + " " + r.URL.Path
	// The listing fits one page; pagination itself is tested at the HTTP boundary.
	if strings.HasSuffix(r.URL.Path, "/all") {
		query.Del("X-Plex-Container-Start")
		query.Del("X-Plex-Container-Size")
	}
	if len(query) != 0 {
		call += "?" + query.Encode()
	}
	fixture.calls = append(fixture.calls, call)
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/library/sections":
		fmt.Fprint(w, `{"MediaContainer":{"size":2,"Directory":[{"key":"31","type":"movie","language":"en-US","refreshing":false,"Location":[{"id":1,"path":"/playback/movies"}]},{"key":"34","type":"show","language":"en-US","refreshing":false,"Location":[{"id":2,"path":"/playback/tv"}]}]}}`)
		return
	case "/library/sections/31/refresh", "/library/sections/34/refresh":
		return
	case "/library/sections/31/all", "/library/sections/34/all":
		var entries []string
		for _, item := range fixture.items {
			if (r.URL.Path == "/library/sections/31/all" && item.kind == "movie") || (r.URL.Path == "/library/sections/34/all" && item.kind == "show") {
				entries = append(entries, fmt.Sprintf(`{"ratingKey":%q,"type":%q,"Guid":[{"id":%q}]}`, item.key, item.kind, item.guid))
			}
		}
		playbackJSON(w, entries...)
		return
	case "/library/metadata/3400/allLeaves":
		var episodes []string
		for _, item := range fixture.items {
			if item.kind == "episode" {
				episodes = append(episodes, item.json(false, ""))
			}
		}
		playbackJSON(w, episodes...)
		return
	}
	for i := range fixture.items {
		item := &fixture.items[i]
		path := "/library/metadata/" + item.key
		switch r.URL.Path {
		case path:
			var streams string
			if !query.Has("includePreferences") {
				streams = item.owner
				if who == "viewer" {
					streams = item.viewer
				}
			}
			playbackJSON(w, item.json(query.Has("includePreferences"), streams))
			return
		case path + "/prefs":
			if fixture.refuseWrite && item.key == "3100" {
				http.Error(w, playbackSecretEcho+" X-Plex-Token="+r.Header.Get("X-Plex-Token"), http.StatusForbidden)
				return
			}
			item.override = query.Get("languageOverride")
			return
		case path + "/refresh":
			if item.key == "3100" && fixture.failRefresh > 0 {
				fixture.failRefresh--
				http.Error(w, playbackSecretEcho, http.StatusServiceUnavailable)
			}
			return
		case fmt.Sprintf("/library/parts/%d", item.part):
			return
		}
	}
	http.NotFound(w, r)
}

func (item playbackItem) json(preferences bool, streams string) string {
	out := fmt.Sprintf(`{"ratingKey":%q,"type":%q`, item.key, item.kind)
	if preferences {
		out += fmt.Sprintf(`,"Preferences":{"size":1,"Setting":[{"id":"languageOverride","value":%q}]}`, item.override)
	}
	if item.part != 0 {
		out += `,"Media":[{"Part":[`
		if item.file == playbackMP4 {
			// Plex still knows the old part, ahead of the path that now belongs to the catalog file.
			out += fmt.Sprintf(`{"id":4100,"file":%q},`, playbackMKV)
		}
		out += fmt.Sprintf(`{"id":%d,"file":%q`, item.part, item.file)
		if streams != "" {
			out += `,"Stream":[` + streams + `]`
		}
		out += `}]}]`
	}
	return out + `}`
}

func playbackJSON(w http.ResponseWriter, items ...string) {
	fmt.Fprintf(w, `{"MediaContainer":{"size":%d,"totalSize":%d,"offset":0,"Metadata":[%s]}}`, len(items), len(items), strings.Join(items, ","))
}

func playbackPrefs(key string) string {
	return "owner GET /library/metadata/" + key + "?includePreferences=1"
}

func playbackOverride(key, value string) string {
	return "owner PUT /library/metadata/" + key + "/prefs?languageOverride=" + value
}

func playbackRefresh(key string) string   { return "owner PUT /library/metadata/" + key + "/refresh" }
func playbackRead(who, key string) string { return who + " GET /library/metadata/" + key }

func (fixture *playbackFixture) sync(label string, prefix []string, lanes ...[]string) {
	fixture.t.Helper()
	err := fixture.d.sync(fixture.t.Context(), fixture.catalog)
	fixture.check(label, err, prefix, lanes...)
}

// Each lane must keep its own order; unrelated titles need not be visited in a
// particular order. The trace also disallows extra calls (including stream writes).
func (fixture *playbackFixture) check(label string, err error, prefix []string, lanes ...[]string) {
	fixture.t.Helper()
	fixture.mu.Lock()
	calls := fixture.calls
	fixture.calls = nil
	fixture.mu.Unlock()
	if err != nil {
		fixture.noSecret(err.Error())
		fixture.t.Fatalf("%s: %v", label, err)
	}
	if len(calls) < len(prefix) || !slices.Equal(calls[:len(prefix)], prefix) {
		fixture.t.Fatalf("%s: calls = %q, want prefix %q", label, calls, prefix)
	}
	for _, call := range calls[len(prefix):] {
		i := slices.IndexFunc(lanes, func(lane []string) bool { return len(lane) != 0 && lane[0] == call })
		if i < 0 {
			fixture.t.Fatalf("%s: unexpected or out-of-order call %q; trace %q; remaining %q", label, call, calls, lanes)
		}
		lanes[i] = lanes[i][1:]
	}
	for _, lane := range lanes {
		if len(lane) != 0 {
			fixture.t.Fatalf("%s: missing calls %q; trace %q", label, lane, calls)
		}
	}
	fixture.now = fixture.now.Add(2 * time.Minute)
}

func (fixture *playbackFixture) noSecret(message string) {
	fixture.t.Helper()
	for _, secret := range []string{playbackAccount, playbackSecretEcho, "X-Plex-Token=S", "X-Plex-Token=U"} {
		if strings.Contains(message, secret) {
			fixture.t.Fatal("Plex failure exposed credentials or an untrusted response body")
		}
	}
}

func (fixture *playbackFixture) wantIssue(scope, subject, reason, detail string) {
	fixture.t.Helper()
	var count int
	var gotSubject, gotReason, params, errorParam, languageParam string
	must(fixture.t, fixture.d.store.pool.QueryRow(fixture.t.Context(), `SELECT count(*),coalesce(min(subject),''),coalesce(min(reason::text),''),
		coalesce(min(params::text),''),coalesce(min(params->>'error'),''),coalesce(min(params->>'language'),'')
		FROM issues WHERE source='plex.sync' AND scope=$1`, scope).Scan(&count, &gotSubject, &gotReason, &params, &errorParam, &languageParam))
	fixture.noSecret(params)
	if reason == "" {
		if count != 0 {
			fixture.t.Fatalf("%s: got %d issues, want none", scope, count)
		}
		return
	}
	detailMatches := strings.Contains(errorParam, detail)
	if reason == "plex_audio_missing" {
		detailMatches = languageParam == detail
	}
	if count != 1 || gotSubject != subject || gotReason != reason || !detailMatches {
		fixture.t.Fatalf("%s: got %d issues, %q %q with params %s, want one %q %q with detail %q", scope, count, gotSubject, gotReason, params, subject, reason, detail)
	}
}

func (fixture *playbackFixture) wantMovie(id int, key, override string, pending, checked bool) {
	fixture.t.Helper()
	var gotKey, gotOverride string
	var gotPending, gotChecked bool
	must(fixture.t, fixture.d.store.pool.QueryRow(fixture.t.Context(), `SELECT coalesce(rating_key,''),coalesce(language_override::text,''),refresh_pending,checked_at IS NOT NULL
		FROM plex_items WHERE movie_id=$1`, id).Scan(&gotKey, &gotOverride, &gotPending, &gotChecked))
	if gotKey != key || gotOverride != override || gotPending != pending || gotChecked != checked {
		fixture.t.Fatalf("movie %d: got key=%q override=%q pending=%v checked=%v, want %q %q %v %v", id, gotKey, gotOverride, gotPending, gotChecked, key, override, pending, checked)
	}
}

func TestPlexMetadataApplyAndRetry(t *testing.T) {
	lookup := []string{playbackSections, playbackMovies}
	matinPrefs, harborPrefs := playbackPrefs("3100"), playbackPrefs("3200")
	write, refresh := playbackOverride("3100", "fr-FR"), playbackRefresh("3100")
	matinStreams, harborStreams := playbackRead("owner", "3100"), playbackRead("owner", "3200")
	harbor := []string{harborPrefs, harborStreams}
	t.Run("applies only the native override and tracks setting changes", func(t *testing.T) {
		fixture := newPlayback(t, false)
		fixture.sync("first lookup", lookup, []string{matinPrefs, write, refresh, matinStreams}, harbor)
		fixture.wantMovie(311, "3100", "fr", false, true)
		fixture.wantMovie(312, "3200", "", false, true)
		fixture.sync("nothing pending", nil)

		fixture.languages("en", "fr")
		fixture.sync("native language changes", []string{playbackSections},
			[]string{matinPrefs, playbackOverride("3100", ""), refresh, matinStreams},
			[]string{harborPrefs, playbackOverride("3200", "en-US"), playbackRefresh("3200"), harborStreams})
		fixture.wantMovie(311, "3100", "", false, true)
		fixture.wantMovie(312, "3200", "en", false, true)
		fixture.languages("fr", "en")
		fixture.languages("en", "fr")
		fixture.sync("setting changed back before a run", nil)
	})

	t.Run("a refused preference write does not block another title", func(t *testing.T) {
		fixture := newPlayback(t, false)
		fixture.change(func() { fixture.refuseWrite = true })
		fixture.sync("write refused", lookup, []string{matinPrefs, write}, harbor)
		fixture.wantIssue("movie/311", "plex", "plex_write_failed", "403")
		fixture.wantMovie(311, "", "", false, false)
		fixture.wantMovie(312, "3200", "", false, true)
		fixture.wantPart(322, "4200", playbackHarbor, 60, "en", "")
		fixture.change(func() { fixture.refuseWrite = false })
		fixture.sync("retry write", lookup, []string{matinPrefs, write, refresh, matinStreams})
		fixture.wantIssue("movie/311", "", "", "")
		fixture.wantMovie(311, "3100", "fr", false, true)
	})

	t.Run("an accepted preference is not rewritten while its refresh is owed", func(t *testing.T) {
		fixture := newPlayback(t, false)
		fixture.change(func() { fixture.failRefresh = 2 })
		fixture.sync("first refresh fails after the write", lookup, []string{matinPrefs, write, refresh}, harbor)
		fixture.wantIssue("movie/311", "plex", "plex_write_failed", "503")
		fixture.wantMovie(311, "3100", "fr", true, false)
		fixture.sync("second refresh fails without a write", []string{playbackSections}, []string{matinPrefs, refresh})
		fixture.wantMovie(311, "3100", "fr", true, false)
		fixture.sync("third refresh succeeds without a write", []string{playbackSections}, []string{matinPrefs, refresh, matinStreams})
		fixture.wantMovie(311, "3100", "fr", false, true)
		fixture.wantIssue("movie/311", "", "", "")
		fixture.sync("no refresh is owed", nil)
	})
}

const (
	playbackE1     = "/playback/tv/Breakwater/Season 01/Breakwater S01E01.mkv"
	playbackE2     = "/playback/tv/Breakwater/Season 01/Breakwater S01E02.mkv"
	playbackShows  = "owner GET /library/sections/34/all?includeGuids=1"
	playbackLeaves = "owner GET /library/metadata/3400/allLeaves"
)

func (fixture *playbackFixture) addSeries() {
	fixture.t.Helper()
	fixture.exec(`INSERT INTO quality_profiles (id,media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		OVERRIDING SYSTEM VALUE VALUES (302,'series','Playback HD',true,'[]','DVD',0,0,0,'playback-series');
		INSERT INTO series (id,tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
		OVERRIDING SYSTEM VALUE VALUES (313,73103,74103,'Breakwater','breakwater','','en','en','continuing','standard','/playback/tv/Breakwater',true,302,'2026-01-05T09:50:00Z');
		INSERT INTO seasons (series_id,season_number,selected) VALUES (313,1,true);
		INSERT INTO media_files (id,series_id,path,size_bytes,modified_at,quality,quality_revision,added_at) OVERRIDING SYSTEM VALUE VALUES
		(323,313,'` + playbackE1 + `',70,'2026-01-05T09:50:00Z','DVD',1,'2026-01-05T09:50:00Z'),
		(324,313,'` + playbackE2 + `',80,'2026-01-05T09:50:00Z','DVD',1,'2026-01-05T09:50:00Z');
		INSERT INTO episodes (series_id,season_number,episode_number,tvdb_id,title,overview,media_file_id) VALUES
		(313,1,1,74104,'First Light','',323),(313,1,2,74105,'Second Light','',324);
		INSERT INTO plex_items (series_id,path,scanned_at)
		SELECT id,path,'2026-01-05T09:58:00Z' FROM series WHERE id=313`)
	fixture.change(func() {
		fixture.items = append(fixture.items,
			playbackItem{key: "3400", kind: "show", guid: "tvdb://74103"},
			playbackItem{
				key: "3410", kind: "episode", part: 4410, file: playbackE1,
				owner:  `{"id":31,"streamType":2,"languageCode":"eng","selected":true}`,
				viewer: `{"id":32,"streamType":2,"languageCode":"deu","selected":true},{"id":33,"streamType":2,"languageCode":"spa"}`,
			},
			playbackItem{
				key: "3420", kind: "episode", part: 4420, file: playbackE2,
				owner:  `{"id":41,"streamType":2,"languageCode":"eng","selected":true}`,
				viewer: `{"id":42,"streamType":2,"languageCode":"deu","selected":true}`,
			})
	})
}

func (fixture *playbackFixture) wantPart(fileID int, part, file string, size int64, audio, native string) {
	fixture.t.Helper()
	var gotFile, gotPart, gotAudio, gotNative string
	var gotSize int64
	must(fixture.t, fixture.d.store.pool.QueryRow(fixture.t.Context(), `SELECT coalesce(part_id,''),path,size_bytes,coalesce(audio_language::text,''),coalesce(native_language::text,'')
		FROM plex_parts WHERE media_file_id=$1`, fileID).Scan(&gotPart, &gotFile, &gotSize, &gotAudio, &gotNative))
	if gotPart != part || gotFile != file || gotSize != size || gotAudio != audio || gotNative != native {
		fixture.t.Fatalf("file %d: got part=%q path=%q size=%d audio=%q native=%q, want %q %q %d %q %q",
			fileID, gotPart, gotFile, gotSize, gotAudio, gotNative, part, file, size, audio, native)
	}
}

func (fixture *playbackFixture) wantNoPart(fileID int) {
	fixture.t.Helper()
	var exists bool
	must(fixture.t, fixture.d.store.pool.QueryRow(fixture.t.Context(), `SELECT EXISTS(SELECT FROM plex_parts WHERE media_file_id=$1)`, fileID).Scan(&exists))
	if exists {
		fixture.t.Fatalf("old Plex part survived scan for changed file %d", fileID)
	}
}

func TestPlexViewerStreamsFollowFileChanges(t *testing.T) {
	fixture := newPlayback(t, true)
	fixture.addSeries()
	fixture.change(func() {
		fixture.items[0].owner = `{"id":12,"streamType":2,"languageCode":"fra","selected":true},{"id":14,"streamType":3,"languageCode":"fra","forced":true,"selected":true}`
		fixture.items[0].viewer = `{"id":11,"streamType":2,"languageCode":"eng","selected":true},{"id":12,"streamType":2,"languageCode":"fra"},` +
			`{"id":13,"streamType":3,"languageCode":"fra","selected":true},{"id":14,"streamType":3,"languageCode":"fra","forced":true}`
		fixture.items[1].viewer = fixture.items[1].owner + `,{"id":22,"streamType":3,"languageCode":"fra","selected":true}`
	})
	sections := []string{playbackSections}
	matin, harbor, show := playbackPrefs("3100"), playbackPrefs("3200"), playbackPrefs("3400")
	matinStreams, harborStreams := playbackRead("viewer", "3100"), playbackRead("viewer", "3200")
	firstEpisode, secondEpisode := playbackRead("viewer", "3410"), playbackRead("viewer", "3420")
	fixture.sync("select streams for the viewer", sections,
		[]string{playbackMovies, matin, playbackOverride("3100", "fr-FR"), playbackRefresh("3100"), matinStreams, "viewer PUT /library/parts/4100?audioStreamID=12&subtitleStreamID=14"},
		[]string{harbor, harborStreams},
		[]string{playbackShows, show, playbackLeaves, firstEpisode}, []string{secondEpisode})
	fixture.wantPart(321, "4100", playbackMKV, 50, "fr", "fr")
	fixture.wantPart(322, "4200", playbackHarbor, 60, "en", "")
	fixture.wantIssue("file/323", playbackE1, "plex_audio_missing", "en")
	fixture.wantIssue("file/324", "", "", "")
	fixture.sync("applied stream rules are not rechecked", nil)

	fixture.change(func() { fixture.items[0].viewer = fixture.items[0].owner }) // Plex now reports the selected French tracks.
	fixture.languages("en", "en")
	fixture.sync("the viewer's subtitle rules change", sections,
		[]string{matin, playbackOverride("3100", ""), playbackRefresh("3100"), matinStreams},
		[]string{harbor, playbackOverride("3200", "en-US"), playbackRefresh("3200"), harborStreams, "viewer PUT /library/parts/4200?subtitleStreamID=0"},
		[]string{show, playbackOverride("3400", "en-US"), playbackRefresh("3400"), playbackLeaves, firstEpisode}, []string{secondEpisode})
	fixture.wantPart(321, "4100", playbackMKV, 50, "fr", "")
	fixture.wantPart(322, "4200", playbackHarbor, 60, "en", "en")

	scan := []string{playbackSections, "owner GET /library/sections/31/refresh?path=" + url.QueryEscape(playbackM)}
	fixture.exec(`UPDATE media_files SET path=$1 WHERE id=321`, playbackMP4)
	fixture.sync("transcode keeps the file ID but moves its path", scan)
	fixture.wantNoPart(321)
	fixture.change(func() {
		fixture.items[0].part, fixture.items[0].file = 4101, playbackMP4
		fixture.items[0].viewer = `{"id":51,"streamType":2,"languageCode":"eng","selected":true},{"id":52,"streamType":2,"languageCode":"fra"},` +
			`{"id":53,"streamType":3,"languageCode":"fra","selected":true}`
	})
	fixture.sync("find the part at the new path", sections, []string{matin, matinStreams, "viewer PUT /library/parts/4101?audioStreamID=52"})
	fixture.wantPart(321, "4101", playbackMP4, 50, "fr", "")

	fixture.exec(`INSERT INTO subtitle_files (media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at)
		VALUES (321,$1,'fr',false,false,'external',100,$2,$2)`, playbackM+"/Matin.fr.srt", fixture.now)
	fixture.sync("new sidecar queues a scan", scan)
	fixture.wantPart(321, "4101", playbackMP4, 50, "fr", "")

	fixture.exec(`UPDATE media_files SET size_bytes=90 WHERE id=321`) // Same added_at, modified_at and path.
	fixture.sync("size-only rewrite after the sidecar scan queues another scan", scan)
	fixture.wantNoPart(321)
	fixture.change(func() {
		fixture.items[0].part = 4102
		fixture.items[0].viewer = `{"id":61,"streamType":2,"languageCode":"eng","selected":true},{"id":62,"streamType":2,"languageCode":"fra"}`
	})
	fixture.sync("find the rewritten part at the same path", sections, []string{matin, matinStreams, "viewer PUT /library/parts/4102?audioStreamID=62"})
	fixture.wantPart(321, "4102", playbackMP4, 90, "fr", "")
	fixture.sync("the new path and size are settled", nil)
}

func TestPlexVerifyRepairsDriftWithoutScanning(t *testing.T) {
	fixture := newPlayback(t, false)
	fixture.exec(`UPDATE plex_items SET rating_key='3100',language_override='fr',checked_at='2026-01-05T09:59:00Z' WHERE movie_id=311;
		UPDATE plex_items SET rating_key='3200',checked_at='2026-01-05T09:59:00Z' WHERE movie_id=312;
		INSERT INTO plex_parts (media_file_id,path,size_bytes,modified_at,part_id,audio_language,native_language,checked_at)
		SELECT id,path,size_bytes,modified_at,'4100','fr','fr','2026-01-05T09:59:00Z' FROM media_files WHERE id=321;
		INSERT INTO plex_parts (media_file_id,path,size_bytes,modified_at,part_id,audio_language,checked_at)
		SELECT id,path,size_bytes,modified_at,'4200','en','2026-01-05T09:59:00Z' FROM media_files WHERE id=322`)
	fixture.sync("the applied snapshot is current", nil)
	fixture.change(func() {
		fixture.items[0].override = "de-DE"
		fixture.items[1].key, fixture.items[1].part = "3201", 4201
	})

	sections := []string{playbackSections}
	matin, oldHarbor, newHarbor := playbackPrefs("3100"), playbackPrefs("3200"), playbackPrefs("3201")
	err := fixture.d.verify(t.Context(), fixture.catalog)
	fixture.check("verify is read-only on Plex", err, sections, []string{matin}, []string{oldHarbor})
	fixture.wantMovie(311, "3100", "fr", false, false)
	fixture.wantMovie(312, "3200", "", false, false)
	fixture.wantPart(322, "4200", playbackHarbor, 60, "en", "")

	fixture.sync("repair metadata and resolve the new key by guid without scanning", sections,
		[]string{matin, playbackOverride("3100", "fr-FR"), playbackRefresh("3100")},
		[]string{oldHarbor, playbackMovies, newHarbor, playbackRead("owner", "3201")})
	fixture.wantMovie(311, "3100", "fr", false, true)
	fixture.wantMovie(312, "3201", "", false, true)
	fixture.wantPart(321, "4100", playbackMKV, 50, "fr", "fr")
	fixture.wantPart(322, "4201", playbackHarbor, 60, "en", "")
	fixture.sync("the repaired snapshot is current", nil)
}
