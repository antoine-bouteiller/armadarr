package parser

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func testCatalog() ([]CatalogEpisode, [4]int32) {
	ids := [4]int32{0, 1, 2, 3}
	aired := time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC)
	return []CatalogEpisode{
		{ID: ids[1], Season: 1, Number: 1, Absolute: 1},
		{ID: ids[2], Season: 1, Number: 2, Absolute: 2, AiredAt: &aired},
		{ID: ids[3], Season: 1, Number: 3, Absolute: 3},
	}, ids
}

func TestMatchEpisodes(t *testing.T) {
	catalog, ids := testCatalog()
	tests := []struct {
		name       string
		seriesType string
		episode    Episode
		want       []int32
	}{
		{"every episode of a multi-episode name", "standard", Episode{Seasons: []int{1}, Episodes: []int{2, 3}}, []int32{ids[2], ids[3]}},
		{"one episode missing from the catalog", "standard", Episode{Seasons: []int{1}, Episodes: []int{3, 4}}, nil},
		{"absolute number of an anime series", "anime", Episode{Absolutes: []int{3}}, []int32{ids[3]}},
		{"absolute number of a standard series", "standard", Episode{Absolutes: []int{3}}, nil},
		{"air date of a daily series", "daily", Episode{AirDate: "2026-01-05"}, []int32{ids[2]}},
		{"air date of a standard series", "standard", Episode{AirDate: "2026-01-05"}, nil},
		{"anime name without absolute numbers falls back to season and episode", "anime", Episode{Seasons: []int{1}, Episodes: []int{1}}, []int32{ids[1]}},
		{"anime absolute missing falls back to season and episode", "anime", Episode{Seasons: []int{1}, Episodes: []int{1}, Absolutes: []int{9}}, []int32{ids[1]}},
		{"daily date missing falls back to season and episode", "daily", Episode{AirDate: "2026-02-01", Seasons: []int{1}, Episodes: []int{3}}, []int32{ids[3]}},
		{"episodes of a multi-season name", "standard", Episode{Seasons: []int{1, 2}, Episodes: []int{1}}, nil},
		{"episode of another season", "standard", Episode{Seasons: []int{2}, Episodes: []int{1}}, nil},
		{"full season names no episode", "standard", Episode{Seasons: []int{1}, FullSeason: true}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := MatchEpisodes(tc.seriesType, tc.episode, catalog)
			if tc.want == nil {
				if !errors.Is(err, ErrNoMatch) || got != nil {
					t.Fatalf("got %v, %v; want ErrNoMatch", got, err)
				}
				return
			}
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestMatchEpisodesRejectsAmbiguousAirDate(t *testing.T) {
	aired := time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC)
	catalog := []CatalogEpisode{
		{ID: 1, Season: 1, Number: 1, AiredAt: &aired},
		{ID: 2, Season: 1, Number: 2, AiredAt: &aired},
	}
	if _, err := MatchEpisodes("daily", Episode{AirDate: "2026-01-05"}, catalog); !errors.Is(err, ErrNoMatch) {
		t.Fatalf("err = %v, want ErrNoMatch", err)
	}
}

func TestMatchEpisodesIgnoresEpisodesWithoutAbsoluteNumber(t *testing.T) {
	catalog := []CatalogEpisode{{ID: 1, Season: 0, Number: 1}}
	if _, err := MatchEpisodes("anime", Episode{Absolutes: []int{0}}, catalog); !errors.Is(err, ErrNoMatch) {
		t.Fatalf("err = %v, want ErrNoMatch", err)
	}
}

func TestMatchEpisodesWithEmptyCatalog(t *testing.T) {
	if _, err := MatchEpisodes("standard", Episode{Seasons: []int{1}, Episodes: []int{1}}, nil); !errors.Is(err, ErrNoMatch) {
		t.Fatalf("err = %v, want ErrNoMatch", err)
	}
}
