package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"testing"
)

func blockFixtureCandidate(t *testing.T, domain *Providers, id string) {
	t.Helper()
	_, err := domain.store.pool.Exec(t.Context(), `INSERT INTO subtitle_blocklist
		(provider, provider_subtitle_id, movie_id, language, title, blocked_at) VALUES ('opensubtitlescom', $1, 1, 'en', 'bad', now())`, id)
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
	const scene = "Example.2004.720p.WEB-DL-GRPNAME"
	const poor = "Example.2004.1080p.BluRay-OTHER"
	var received sync.Map
	driver := fixtureDriver{kind: OpenSubtitlesCom, open: func(_ json.RawMessage, raw json.RawMessage, client *http.Client) (Session, error) {
		var creds Credentials
		if err := json.Unmarshal(raw, &creds); err != nil {
			return nil, err
		}
		return fixtureSession{
			search: func(ctx context.Context, query Query) ([]Candidate, error) {
				received.Store(creds.Username, query.MovieHash)
				if err := request(ctx, client, "search"); err != nil {
					return nil, err
				}
				locator := "/result/" + creds.Username
				if creds.Username == "opt" {
					return []Candidate{
						{ID: "hash", Language: "en", HashMatch: true, ReleaseName: poor},
						{ID: "dup", Language: "en", ReleaseName: scene, DownloadURI: locator},
						{ID: "good", Language: "en", ReleaseName: "Example.2004.720p.WEB-DL-DIFFERENT"},
					}, nil
				}
				return []Candidate{
					{ID: "z", ProviderID: 9999, Kind: Gestdown, Language: "en", ReleaseName: scene},
					{ID: "a", Language: "en", HearingImpaired: true, ReleaseName: scene},
					{ID: "dup", Language: "en", ReleaseName: poor, HashMatch: true, DownloadURI: locator},
					{ID: "blocked", Language: "en", ReleaseName: scene},
					{ID: "french", Language: "fr", ReleaseName: scene},
					{ID: "forced", Language: "en", Forced: true, ReleaseName: scene},
				}, nil
			},
			download: func(ctx context.Context, c Candidate) ([]byte, error) {
				if c.DownloadURI != "/result/"+creds.Username || creds.Username != "opt" {
					return nil, &Error{Failure: InvalidResponse}
				}
				return []byte(validSRT), request(ctx, client, "content")
			},
		}, nil
	}}
	domain := New(store, []Driver{driver}, Clients{Direct: client})
	makeAccount := func(name string, priority int32, hash bool) Config {
		account, err := domain.Create(ctx, OpenSubtitlesCom, Change{
			Name: &name, Priority: &priority, Enabled: new(true), Settings: &Settings{UseHash: hash},
			Credentials: &Credentials{APIKey: "fake-key", Username: name, Password: "fake-password"},
		})
		must(t, err)
		return account
	}
	first := makeAccount("first", 5, false)
	second := makeAccount("second", 5, false)
	want := movieWant
	want.MovieHash, want.SceneName = "0000000000020010", scene
	hashWanted, err := domain.WantsMovieHash(ctx, want)
	must(t, err)
	if hashWanted {
		t.Fatal("accounts with hashing disabled requested hashing")
	}
	opt := makeAccount("opt", 20, true)
	hashWanted, err = domain.WantsMovieHash(ctx, want)
	must(t, err)
	if !hashWanted {
		t.Fatal("hash opt-in did not request hashing")
	}
	blockFixtureCandidate(t, domain, "blocked")
	candidates, err := domain.Candidates(ctx, want)
	must(t, err)
	var order []string
	for _, candidate := range candidates {
		if candidate.Kind != OpenSubtitlesCom || (candidate.HashMatch && candidate.ID != "hash") {
			t.Fatalf("candidate kept untrusted finding metadata: %+v", candidate)
		}
		order = append(order, fmt.Sprintf("%d:%s", candidate.ProviderID, candidate.ID))
	}
	key := func(config Config, id string) string { return fmt.Sprintf("%d:%s", config.ID, id) }
	expected := []string{key(opt, "hash"), key(first, "z"), key(first, "a"), key(second, "z"), key(second, "a"), key(opt, "dup"), key(opt, "good"), key(first, "dup"), key(second, "dup")}
	if !slices.Equal(order, expected) || !candidates[2].HearingImpaired {
		t.Fatalf("ranked order = %v, want %v", order, expected)
	}
	for _, item := range []struct{ account, hash string }{{"first", ""}, {"second", ""}, {"opt", want.MovieHash}} {
		if got, ok := received.Load(item.account); !ok || got != item.hash {
			t.Fatalf("%s got hash %q, want %q", item.account, got, item.hash)
		}
	}
	_, attempted, err := domain.Download(ctx, candidates[5])
	if !attempted || err != nil {
		t.Fatalf("download did not use finding account and locator: %t, %v", attempted, err)
	}
	blockFixtureCandidate(t, domain, "dup")
	for _, candidate := range []Candidate{candidates[5], candidates[7], candidates[8]} {
		if _, attempted, err := domain.Download(ctx, candidate); attempted || err != nil {
			t.Fatalf("download of newly blocked shared key: %t, %v", attempted, err)
		}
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
	createAccount(t, domain, Gestdown, "Shows", 1, false)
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
	shows := createAccount(t, domain, Gestdown, "Needs both lookups", 1, false)
	healthy := createAccount(t, domain, OpenSubtitlesCom, "Healthy", 2, false)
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
