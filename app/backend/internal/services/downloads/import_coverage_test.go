package downloads

import (
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

func TestEmptyInspectionDoesNotDisplayPredictedEpisodes(t *testing.T) {
	link := encodeLink(&activity.Link{Media: activity.Media{SeriesID: 9, EpisodeIDs: []int32{1, 2, 3}}, EffectiveEpisodeIDs: []int32{}})
	series := link.GetCoverage().GetSeries()
	if series.GetSeriesId() != 9 || len(series.GetEpisodeIds()) != 0 || link.GetImported() {
		t.Fatalf("encoded %v; want series 9 with no effective episodes and no import credit", link)
	}
}
