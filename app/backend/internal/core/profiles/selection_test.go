package profiles

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

func TestLimitJSONPreservesOverrideType(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want Limit
	}{
		{`0`, Limit{Value: 0}},
		{`1999.5`, Limit{Value: 1999.5}},
		{`"unlimited"`, Limit{Unlimited: true}},
	} {
		var got Limit
		if err := json.Unmarshal([]byte(tc.raw), &got); err != nil || got != tc.want {
			t.Fatalf("decode %s = %+v, %v; want %+v", tc.raw, got, err, tc.want)
		}
		if raw, err := json.Marshal(got); err != nil || string(raw) != tc.raw {
			t.Fatalf("encode %+v = %s, %v; want %s", got, raw, err, tc.raw)
		}
	}
	for _, raw := range []string{`"0"`, `null`, `true`, `{}`, `"Unlimited"`} {
		var got Limit
		if err := json.Unmarshal([]byte(raw), &got); err == nil {
			t.Errorf("accepted %s as a limit", raw)
		}
	}
}

func TestSelectionChecksEarlierRulesAcrossMediaKinds(t *testing.T) {
	index := GuideIndex{
		Movie: KindIndex{Profiles: map[string]GuideEntry{"movie-profile": {}}},
		Series: KindIndex{Presets: map[string]trash.Preset{"test-preset": {
			Qualities: []trash.Quality{{Name: "WEBDL-1080p", Min: 10, Preferred: 15, Max: 20}},
		}}},
	}
	sel := Selection{
		Movie:  KindSelection{QualityProfiles: []SelectedProfile{{TrashID: "movie-profile"}, {TrashID: "movie-profile"}}},
		Series: KindSelection{QualityDefinition: &SelectedDefinition{Type: "test-preset", Qualities: []SizeOverride{{Name: "BluRay-720p"}}}},
	}
	var invalid *InvalidSelection
	if err := validateSelection(index, sel); !errors.As(err, &invalid) || invalid.MediaKind != parser.MediaSeries || invalid.Subject != "BluRay-720p" {
		t.Fatalf("first invalid selection = %#v (%v); want unknown series preset quality before duplicate movie profile", invalid, err)
	}
}

func TestSizeResolutionUsesRatioAfterOverridesAndNormalizesLimits(t *testing.T) {
	for _, tc := range []struct {
		name     string
		kind     parser.MediaKind
		q        trash.Quality
		override SizeOverride
		ratio    *float64
		want     qualitySize
		valid    bool
	}{
		{
			name: "ratio replaces preference and rounds the midpoint to even", kind: parser.MediaMovie,
			q: trash.Quality{Min: 5, Preferred: 10, Max: 20}, override: SizeOverride{Min: pointer(11.0), Preferred: &Limit{Unlimited: true}}, ratio: pointer(0.25),
			want: qualitySize{Min: 11, Preferred: pointer(13.2), Max: pointer(20.0)}, valid: true,
		},
		{
			name: "series caps ratio at the preference limit", kind: parser.MediaSeries,
			q: trash.Quality{Min: 15, Preferred: 995, Max: 1000}, ratio: pointer(0.5),
			want: qualitySize{Min: 15, Preferred: pointer(505.0)}, valid: true,
		},
		{
			name: "inclusive movie limits", kind: parser.MediaMovie,
			q:    trash.Quality{Min: 0, Preferred: 1999, Max: 2000},
			want: qualitySize{Min: 0}, valid: true,
		},
		{
			name: "explicitly unlimited preferred is above a numeric max at the storage ceiling", kind: parser.MediaMovie,
			q: trash.Quality{Min: 0, Preferred: 10, Max: 2000}, override: SizeOverride{Preferred: &Limit{Unlimited: true}},
		},
		{
			name: "storage ceiling does not make equal numeric preferred and max invalid", kind: parser.MediaMovie,
			q:    trash.Quality{Min: 0, Preferred: 1999, Max: 1999},
			want: qualitySize{Min: 0, Max: pointer(1999.0)}, valid: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := resolveSize(tc.kind, tc.q, tc.override, tc.ratio)
			if ok != tc.valid || ok && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("resolve size = %+v, %t; want %+v, %t", got, ok, tc.want, tc.valid)
			}
		})
	}
}

func pointer[T any](value T) *T { return &value }
