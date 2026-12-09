package grabbing

import (
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing/evaluation"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestNamedSubtitleLanguagesDoNotPassAudioGateOrScore(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `
		INSERT INTO quality_profiles(media_kind, name, upgrade_allowed, items, cutoff, min_format_score,
		                             cutoff_format_score, min_upgrade_format_score, trash_id)
		VALUES ('movie', 'Movie audio', false, '[{"name":"Bluray-1080p","allowed":true}]', 'Bluray-1080p', 0, 0, 0, 'movie-audio'),
		       ('series', 'Series audio', false, '[{"name":"Bluray-1080p","allowed":true}]', 'Bluray-1080p', 0, 0, 0, 'series-audio');
		INSERT INTO custom_formats(media_kind, name, include_in_rename, specifications, trash_id)
		VALUES ('movie', 'English Audio', false, '[{"implementation":"LanguageSpecification","fields":{"value":1}}]', 'en-audio'),
		       ('series', 'English Audio', false, '[{"implementation":"LanguageSpecification","fields":{"value":1}}]', 'en-audio');
		INSERT INTO quality_profile_scores
		SELECT p.id, f.id, 10 FROM quality_profiles p JOIN custom_formats f USING (media_kind);
	`); err != nil {
		t.Fatal(err)
	}

	aired := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, release string
		kind          library.MediaKind
		englishAudio  bool
	}{
		{"movie dub", "Arrival.2016.1080p.BluRay.FRENCH.ENGLISH-SUBS.x264-GRP", library.MediaMovie, false},
		{"movie audio control", "Arrival.2016.1080p.BluRay.ENGLISH.FRENCH-SUBS.x264-GRP", library.MediaMovie, true},
		{"series dub", "Severance.S01E01.1080p.BluRay.FRENCH.ENGLISH-SUBS.x264-GRP", library.MediaSeries, false},
		{"series audio control", "Severance.S01E01.1080p.BluRay.ENGLISH.FRENCH-SUBS.x264-GRP", library.MediaSeries, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var id int32
			if err := pool.QueryRow(ctx, `SELECT id FROM quality_profiles WHERE media_kind = $1`, tc.kind).Scan(&id); err != nil {
				t.Fatal(err)
			}
			profile, err := evaluation.LoadProfile(ctx, pool, id)
			if err != nil {
				t.Fatal(err)
			}
			input := evaluation.Input{
				Facts: parsedFacts(ParseRelease(tc.release, tc.kind), tc.release, 0, "en"),
				Now:   aired.Add(time.Hour), OriginalLanguage: "en",
			}
			if tc.kind == library.MediaSeries {
				input.Episodes = []evaluation.Episode{{ID: 1, AiredAt: &aired}}
			}
			verdict := profile.Evaluate(input)
			var reasons []evaluation.Reason
			var formats []evaluation.MatchedFormat
			if tc.englishAudio {
				formats = []evaluation.MatchedFormat{{Name: "English Audio", Value: 10}}
			} else {
				reasons = []evaluation.Reason{{Code: evaluation.ReasonNotOriginalAudio}}
			}
			if !input.Facts.Parsed || verdict.Eligible() != tc.englishAudio || !slices.Equal(verdict.Reasons, reasons) ||
				!verdict.Score.Known || !slices.Equal(verdict.Score.MatchedFormats, formats) {
				t.Fatalf("audio languages %v gave %+v, want eligibility %t, reasons %v and formats %v",
					input.Facts.Languages, verdict, tc.englishAudio, reasons, formats)
			}
		})
	}
}
