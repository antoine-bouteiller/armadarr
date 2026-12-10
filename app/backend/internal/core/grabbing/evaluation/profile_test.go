package evaluation

import (
	"errors"
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func TestLoadProfileReadsCurrentSyncedInputs(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	if _, err := pool.Exec(ctx, `
		INSERT INTO trash_guide_indexes VALUES ('movie', 'unused', 1, 'not consulted', now());
		INSERT INTO quality_profiles (media_kind, name, upgrade_allowed, items, cutoff, min_format_score,
		                              cutoff_format_score, min_upgrade_format_score, trash_id)
		VALUES ('movie', 'Streaming', true, '[{"name":"Web group","allowed":true,"items":["WEBDL-1080p","WEBRip-1080p"]}]', 'Web group', 10, 100, 5, 'movie-web'),
		       ('movie', 'Other profile', true, '[{"name":"WEBDL-1080p","allowed":true}]', 'WEBDL-1080p', 0, 0, 1, 'other-web'),
	       ('series', 'Streaming', true, '[{"name":"WEBDL-1080p","allowed":true}]', 'WEBDL-1080p', 0, 0, 1, 'series-web');
		INSERT INTO custom_formats (media_kind, name, include_in_rename, specifications, trash_id)
		VALUES ('movie', 'Good streaming', true, '[{"implementation":"ReleaseTitleSpecification","required":true,"fields":{"value":"atmos"}},
		                                           {"implementation":"SourceSpecification","required":true,"fields":{"value":7}}]', 'streaming'),
		       ('movie', 'Bad group', false, '[{"implementation":"ReleaseGroupSpecification","fields":{"value":"^bad$"}}]', 'group'),
		       ('movie', 'Not scored here', false, '[{"implementation":"ReleaseTitleSpecification","fields":{"value":"atmos"}}]', 'other'),
	       ('series', 'Wrong kind', false, '[{"implementation":"ReleaseTitleSpecification","fields":{"value":"atmos"}}]', 'streaming');
		INSERT INTO quality_profile_scores
		SELECT p.id, f.id, CASE f.trash_id WHEN 'group' THEN -25 ELSE 30 END
		FROM quality_profiles p JOIN custom_formats f USING (media_kind)
		WHERE (f.trash_id = 'other') = (p.trash_id = 'other-web');
		INSERT INTO quality_definitions VALUES ('movie', 'WEBDL-1080p', 0, 8, 10), ('series', 'WEBDL-1080p', 40, NULL, NULL);
	`); err != nil {
		t.Fatal(err)
	}
	var id int32
	if err := pool.QueryRow(ctx, `SELECT id FROM quality_profiles WHERE trash_id = 'movie-web'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	facts := Facts{
		Parsed: true, Title: "Film.2026.1080p.WEB-DL.Atmos-BAD", ReleaseGroup: "BAD",
		Quality: parser.Quality{Name: "WEBDL-1080p", Source: 7}, Languages: []string{"en"}, SizeBytes: 1100 << 20,
	}
	load := func() *Profile {
		t.Helper()
		profile, err := LoadProfile(ctx, pool, id)
		if err != nil {
			t.Fatal(err)
		}
		return profile
	}
	profile := load()
	score := profile.Score(facts, "en")
	want := []MatchedFormat{{Name: "Bad group", Value: -25}, {Name: "Good streaming", Value: 30, IncludeInRename: true}}
	if !score.Known || score.Value != 5 || !slices.Equal(score.MatchedFormats, want) {
		t.Fatalf("score = %+v, want known 5 with %+v", score, want)
	}
	if v := profile.Evaluate(Input{Facts: facts, OriginalLanguage: "en"}); !v.QualityAllowed || v.Eligible() || !slices.Equal(v.Reasons, []Reason{{Code: ReasonScoreBelowMinimum}}) {
		t.Fatalf("known 5 on the movie's allowed ladder and exact max size = %+v, want only floor rejection", v)
	}
	facts.ReleaseGroup = "OTHER"
	if v := profile.Evaluate(Input{Facts: facts, OriginalLanguage: "en"}); !v.Eligible() || v.PreferredDistance == nil || *v.PreferredDistance != 220 {
		t.Fatalf("movie profile verdict = %+v, want eligible with 220 MiB preferred distance", v)
	}
	if score := profile.Score(facts, "en"); !score.Known || score.Value != 30 {
		t.Fatalf("score with only the positive format = %+v, want known 30", score)
	}
	facts.Quality.Source = 8
	if score := profile.Score(facts, "en"); !score.Known || score.Value != 0 {
		t.Fatalf("score with only the title condition satisfied = %+v, want known 0", score)
	}

	if _, err := pool.Exec(ctx, `UPDATE quality_profile_scores SET score = 42
		WHERE quality_profile_id = $1 AND score = 30`, id); err != nil {
		t.Fatal(err)
	}
	facts.Quality.Source = 7
	if s := load().Score(facts, "en"); !s.Known || s.Value != 42 {
		t.Fatalf("reloaded score = %+v, want 42 from current rows", s)
	}
	if _, err := LoadProfile(ctx, pool, -1); !errors.Is(err, profiles.ErrProfileNotFound) {
		t.Fatalf("unknown profile error = %v, want ErrProfileNotFound", err)
	}
}
