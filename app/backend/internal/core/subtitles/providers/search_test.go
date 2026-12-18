package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

func blockFixtureCandidate(t *testing.T, domain *Providers, kind Kind, id string) {
	t.Helper()
	_, err := domain.store.pool.Exec(t.Context(), `INSERT INTO subtitle_blocklist
		(provider, provider_subtitle_id, movie_id, language, title, blocked_at) VALUES ($1, $2, 1, 'en', 'bad', now())`, kind, id)
	must(t, err)
}

func TestRankUsesPerAccountHashSceneEvidenceAndStableTies(t *testing.T) {
	store, pool, _ := openStore(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO quality_profiles (media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','HD',true,'[]','DVD',0,0,0,'hd');
		INSERT INTO movies (tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		VALUES (1,'Example','example','','fr','en','/movies/1','released',1,now())`)
	must(t, err)
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) { return response(req), nil })}
	const scene = "Example.S01E01.720p.WEB-DL-GRPNAME"
	const pack = "Example.S01.1080p.BluRay-OTHER"
	var receivedHash string
	openSubtitles := fixtureDriver{kind: OpenSubtitlesCom, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{
			search: func(ctx context.Context, query Query) ([]Candidate, error) {
				receivedHash = query.MovieHash
				return []Candidate{
					{ID: "hash", Language: "en", HashMatch: true, ReleaseName: pack},
					{ID: "z", ProviderID: 9999, Kind: Gestdown, Language: "en", ReleaseName: scene, DownloadURI: "/finding-locator"},
					{ID: "a", Language: "en", HearingImpaired: true, ReleaseName: scene},
					{ID: "blocked", Language: "en"},
					{ID: "french", Language: "fr"},
				}, request(ctx, client, "search")
			},
			download: func(ctx context.Context, c Candidate) ([]byte, error) {
				if c.DownloadURI != "/finding-locator" {
					return nil, &Error{Failure: InvalidResponse}
				}
				return []byte(validSRT), request(ctx, client, "content")
			},
		}, nil
	}}
	subvault := fixtureDriver{kind: Gestdown, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{search: func(ctx context.Context, _ Query) ([]Candidate, error) {
			return []Candidate{
				{ID: "pack", Language: "en", ReleaseName: "BluRay OTHER"},
				{ID: "file", Language: "en", ReleaseName: "GRPNAME"},
				{ID: "blocked", Language: "en"},
				{ID: "forced", Language: "en", Forced: true},
			}, request(ctx, client, "episode")
		}}, nil
	}}
	domain := New(store, []Driver{subvault, openSubtitles}, Clients{Direct: client})
	account := enableAccount(t, domain, OpenSubtitlesCom, true)
	enableAccount(t, domain, Gestdown, false)
	blockFixtureCandidate(t, domain, OpenSubtitlesCom, "blocked")
	blockFixtureCandidate(t, domain, Gestdown, "blocked")
	want := Query{MediaKind: Episode, TVDBID: 42, IMDbID: "tt0133093", Episode: 1, Language: "en", SceneName: scene, MovieHash: "0000000000020010"}
	for _, tc := range []struct {
		useHash bool
		scene   string
		order   []string
	}{
		// The BluRay pack contradicts the WEB-DL scene, so its hash claim is dropped.
		{true, scene, []string{"z", "a", "file", "hash", "pack"}},
		{false, scene, []string{"z", "a", "file", "hash", "pack"}},
		{false, "unknown", []string{"hash", "z", "a", "pack", "file"}},
	} {
		_, err := domain.Update(ctx, account.ID, Change{Settings: &Settings{UseHash: tc.useHash}})
		must(t, err)
		want.SceneName = tc.scene
		hashWanted, err := domain.WantsMovieHash(ctx, want)
		must(t, err)
		candidates, err := domain.Candidates(ctx, want)
		must(t, err)
		if hashWanted != tc.useHash || (receivedHash != "") != tc.useHash {
			t.Fatalf("hash requested=%t, sent=%q, want enabled=%t", hashWanted, receivedHash, tc.useHash)
		}
		var order []string
		for _, candidate := range candidates {
			order = append(order, candidate.ID)
		}
		if !slices.Equal(order, tc.order) {
			t.Fatalf("hash=%t scene=%q: ranked order = %v, want %v", tc.useHash, tc.scene, order, tc.order)
		}
		if !tc.useHash && tc.scene == scene {
			first := candidates[0]
			if first.ProviderID != account.ID || first.Kind != account.Kind || !candidates[1].HearingImpaired {
				t.Fatalf("lost finding account or compatible hearing-impaired result: %+v", candidates)
			}
			if _, attempted, err := domain.Download(ctx, first); !attempted || err != nil {
				t.Fatalf("download did not use finding account and locator: %t, %v", attempted, err)
			}
			blockFixtureCandidate(t, domain, OpenSubtitlesCom, first.ID)
			if _, attempted, err := domain.Download(ctx, first); attempted || err != nil {
				t.Fatalf("download of newly blocked key: %t, %v", attempted, err)
			}
			_, err := pool.Exec(ctx, `DELETE FROM subtitle_blocklist WHERE provider_subtitle_id = $1`, first.ID)
			must(t, err)
		}
	}
}

func TestRankDoesNotUseEnumerationOrIDForDriverTies(t *testing.T) {
	store, _, _ := openStore(t)
	domain := New(store, nil, Clients{})
	subvault := Candidate{ProviderID: 1, Kind: Gestdown, ID: "subvault", Language: "en"}
	openSubtitles := Candidate{ProviderID: 2, Kind: OpenSubtitlesCom, ID: "opensubtitles", Language: "en"}
	got, err := domain.rank(t.Context(), Query{Language: "en"}, []callResult{
		{candidates: []Candidate{subvault}}, {candidates: []Candidate{openSubtitles}},
	})
	must(t, err)
	if !slices.Equal(got, []Candidate{openSubtitles, subvault}) {
		t.Fatalf("ranked order with inverted priority and IDs = %v", got)
	}
}

func TestRankWeighsGroupThenServiceThenSourceThenResolution(t *testing.T) {
	store, _, _ := openStore(t)
	domain := New(store, nil, Clients{})
	const scene = "Show.S01E01.1080p.AMZN.WEB-DL.DDP5.1.H.264-GRP"
	for _, tc := range []struct {
		name       string
		kind       Kind
		candidates []Candidate
		want       []string
	}{
		{"opensubtitles", OpenSubtitlesCom, []Candidate{
			{ID: "resolution", ReleaseName: "Show.S01E01.1080p.HDTV.x264-OTHER"},
			{ID: "source", ReleaseName: "Show.S01E01.720p.NF.WEB-DL.DDP5.1.H.264-OTHER"},
			{ID: "source+resolution", ReleaseName: "Show.S01E01.1080p.NF.WEB-DL.DDP5.1.H.264-OTHER"},
			{ID: "service", ReleaseName: "Show.S01E01.720p.AMZN.WEBRip.x264-OTHER"},
			{ID: "group", ReleaseName: "Show.S01E01.720p.HDTV.x264-GRP"},
			{ID: "contradicted hash", HashMatch: true, ReleaseName: "Show.S01E01.1080p.BluRay.x264-OTHER"},
			{ID: "uncontradicted hash", HashMatch: true},
		}, []string{"uncontradicted hash", "group", "service", "source+resolution", "source", "resolution", "contradicted hash"}},
		// Each Subvault version entry is a separate release, so entries never add up.
		{"subvault", Gestdown, []Candidate{
			{ID: "none", ReleaseName: "BluRay OTHER"},
			{ID: "source", ReleaseName: "WEB-DL"},
			{ID: "service", ReleaseName: "AMZN-NTb"},
			{ID: "split", ReleaseName: "WEB-DL, AMZN-NTb"},
			{ID: "group", ReleaseName: "GRP"},
		}, []string{"group", "service", "split", "source", "none"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for idx := range tc.candidates {
				tc.candidates[idx].Kind, tc.candidates[idx].Language = tc.kind, "en"
			}
			got, err := domain.rank(t.Context(), Query{MediaKind: Episode, Language: "en", SceneName: scene}, []callResult{{candidates: tc.candidates}})
			must(t, err)
			var order []string
			for _, candidate := range got {
				order = append(order, candidate.ID)
			}
			if !slices.Equal(order, tc.want) {
				t.Fatalf("ranked order = %v, want %v", order, tc.want)
			}
		})
	}
}

func TestSubvaultUsesOnlyWholeSceneGroupEvidence(t *testing.T) {
	store, _, _ := openStore(t)
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) { return response(req), nil })}
	driver := fixtureDriver{kind: Gestdown, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{search: func(ctx context.Context, _ Query) ([]Candidate, error) {
			return []Candidate{
				{ID: "prefix", Language: "en", ReleaseName: "NOTREWARD", HashMatch: true},
				{ID: "suffix", Language: "en", ReleaseName: "REWARD2"},
				{ID: "whole", Language: "en", ReleaseName: "OTHER, reward "},
				{ID: "space", Language: "en", ReleaseName: "BluRay REWARD"},
				{ID: "dash", Language: "en", ReleaseName: "BDRip.XviD-REWARD"},
			}, request(ctx, client, "episodes")
		}}, nil
	}}
	domain := New(store, []Driver{driver}, Clients{Direct: client})
	enableAccount(t, domain, Gestdown, false)
	want := Query{MediaKind: Episode, Language: "en", TVDBID: 42, Episode: 1, SceneName: "Show.S00E01.720p.WEB-DL-REWARD"}
	for _, tc := range []struct {
		scene string
		order []string
	}{
		{want.SceneName, []string{"whole", "space", "dash", "prefix", "suffix"}},
		{"", []string{"prefix", "suffix", "whole", "space", "dash"}},
		{"unknown", []string{"prefix", "suffix", "whole", "space", "dash"}},
	} {
		want.SceneName = tc.scene
		candidates, err := domain.Candidates(t.Context(), want)
		must(t, err)
		var order []string
		for _, candidate := range candidates {
			order = append(order, candidate.ID)
		}
		if !slices.Equal(order, tc.order) {
			t.Fatalf("scene %q order = %v, want %v", tc.scene, order, tc.order)
		}
	}
}

func TestFailedMultiHopSearchDiscardsOnlyItsOwnPartialResults(t *testing.T) {
	store, pool, _ := openStore(t)
	var direct, solving []string
	directClient := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		direct = append(direct, req.URL.Path)
		return response(req), nil
	})}
	solvingClient := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		solving = append(solving, req.URL.Path)
		return response(req), nil
	})}
	openSubtitles := fixtureDriver{kind: OpenSubtitlesCom, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{search: func(ctx context.Context, _ Query) ([]Candidate, error) {
			return []Candidate{{ID: "good", Language: "en"}}, request(ctx, client, "direct-search")
		}}, nil
	}}
	subvault := fixtureDriver{kind: Gestdown, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{search: func(ctx context.Context, _ Query) ([]Candidate, error) {
			if err := request(ctx, client, "first-show"); err != nil {
				return nil, err
			}
			if err := request(ctx, client, "second-show"); err != nil {
				return nil, err
			}
			return []Candidate{{ID: "partial", Language: "en"}}, &Error{Failure: RateLimited}
		}}, nil
	}}
	domain := New(store, []Driver{openSubtitles, subvault}, Clients{Direct: directClient, Solving: solvingClient})
	shows := enableAccount(t, domain, Gestdown, false)
	healthy := enableAccount(t, domain, OpenSubtitlesCom, false)
	want := Query{MediaKind: Episode, TVDBID: 42, IMDbID: "tt0133093", Episode: 1, Language: "en"}
	got, err := domain.Candidates(t.Context(), want)
	must(t, err)
	if len(got) != 1 || got[0].ID != "good" || got[0].ProviderID != healthy.ID {
		t.Fatalf("provider failure should only discard its own partial results: %v", got)
	}
	if !slices.Equal(direct, []string{"/direct-search"}) || !slices.Equal(solving, []string{"/first-show", "/second-show"}) {
		t.Fatalf("supplied client selection: direct=%v solving=%v", direct, solving)
	}
	if got := callResults(t, pool, shows.ID); !slices.Equal(got, []string{"automatic_search:rate_limited"}) {
		t.Fatalf("multi-hop failure should be a single logical call: %v", got)
	}
}
