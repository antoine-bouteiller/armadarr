package series

import (
	"testing"
)

func TestHaveYearZeroWhenTitleDoesntHaveAYear(t *testing.T) {
	title := "Series.Title.S01E01.pilot.720p.hdtv"
	runFixture(t, "SeriesTitleInfoFixture.should_have_year_zero_when_title_doesnt_have_a_year", title, func(f *fixtureCheck) {
		result := fixtureTitle(f, title).SeriesTitleInfo
		wantEqual(f, "Year", result.Year, 0)
	})
}

func TestHaveSameTitleForTitleAndTitleWithoutYearWhenTitleDoesntHaveAYear(t *testing.T) {
	title := "Series.Title.S01E01.pilot.720p.hdtv"
	runFixture(t, "SeriesTitleInfoFixture.should_have_same_title_for_title_and_title_without_year_when_title_doesnt_have_a_year", title, func(f *fixtureCheck) {
		result := fixtureTitle(f, title).SeriesTitleInfo
		wantEqual(f, "Title", result.Title, result.TitleWithoutYear)
	})
}

func TestHaveYearWhenTitleHasAYear(t *testing.T) {
	title := "Series.Title.2004.S01E01.pilot.720p.hdtv"
	runFixture(t, "SeriesTitleInfoFixture.should_have_year_when_title_has_a_year", title, func(f *fixtureCheck) {
		result := fixtureTitle(f, title).SeriesTitleInfo
		wantEqual(f, "Year", result.Year, 2004)
	})
}

func TestHaveYearInTitleWhenTitleHasAYear(t *testing.T) {
	title := "Series.Title.2004.S01E01.pilot.720p.hdtv"
	runFixture(t, "SeriesTitleInfoFixture.should_have_year_in_title_when_title_has_a_year", title, func(f *fixtureCheck) {
		result := fixtureTitle(f, title).SeriesTitleInfo
		wantEqual(f, "Title", result.Title, "Series Title 2004")
	})
}

func TestTitleWithoutYearShouldNotContainYear(t *testing.T) {
	title := "Series.Title.2004.S01E01.pilot.720p.hdtv"
	runFixture(t, "SeriesTitleInfoFixture.should_title_without_year_should_not_contain_year", title, func(f *fixtureCheck) {
		result := fixtureTitle(f, title).SeriesTitleInfo
		wantEqual(f, "TitleWithoutYear", result.TitleWithoutYear, "Series Title")
	})
}
