package series

import (
	"strings"
	"testing"
)

func TestNormalizeSeriesTitle(t *testing.T) {
	for _, tc := range []struct {
		parsedSeriesName string
		seriesName       string
	}{
		{"Series", "series"},
		{"Series (2009)", "series2009"},
		{"Series.2010", "series2010"},
		{"Series_and_Title_Sonarr", "seriestitlesonarr"},
	} {
		runFixture(t, "NormalizeSeriesTitleFixture.should_normalize_series_title", tc.parsedSeriesName, func(f *fixtureCheck) {
			result := cleanTitle(f.s, tc.parsedSeriesName)
			wantEqual(f, "result", result, tc.seriesName)
		})
	}
}

func TestRemoveSpecialCharactersAndCasing(t *testing.T) {
	for _, tc := range []struct {
		dirty string
		clean string
	}{
		{"CaPitAl", "capital"},
		{"peri.od", "period"},
		{"this.^&%^**$%@#$!That", "thisthat"},
		{"test/test", "testtest"},
		{"90210", "90210"},
		{"24", "24"},
		{"Test: Something à Deux", "testsomethingdeux"},
		{"Parler à", "parlera"},
		{"Ríkið", "rikid"},
	} {
		runFixture(t, "NormalizeSeriesTitleFixture.should_remove_special_characters_and_casing", tc.dirty, func(f *fixtureCheck) {
			result := cleanTitle(f.s, tc.dirty)
			wantEqual(f, "result", result, tc.clean)
		})
	}
}

func TestRemoveCommonWordsFromMiddleOfTitle(t *testing.T) {
	for _, tc := range []struct {
		word string
	}{
		{"the"},
		{"and"},
		{"or"},
		{"an"},
		{"of"},
	} {
		runFixture(t, "NormalizeSeriesTitleFixture.should_remove_common_words_from_middle_of_title", tc.word, func(f *fixtureCheck) {
			for _, format := range []string{"word.{0}.word", "word {0} word", "word-{0}-word"} {
				input := strings.ReplaceAll(format, "{0}", tc.word)
				wantEqual(f, input, cleanTitle(f.s, input), "wordword")
			}
		})
	}
}

func TestNotRemoveCommonWordsFromEndOfTitle(t *testing.T) {
	for _, tc := range []struct {
		word string
	}{
		{"the"},
		{"and"},
		{"or"},
		{"an"},
		{"of"},
	} {
		runFixture(t, "NormalizeSeriesTitleFixture.should_not_remove_common_words_from_end_of_title", tc.word, func(f *fixtureCheck) {
			for _, format := range []string{"word.word.{0}", "word-word-{0}", "word-word {0}"} {
				input := strings.ReplaceAll(format, "{0}", tc.word)
				wantEqual(f, input, cleanTitle(f.s, input), "wordword"+strings.ToLower(tc.word))
			}
		})
	}
}

func TestRemoveAFromMiddleOfTitle(t *testing.T) {
	runFixture(t, "NormalizeSeriesTitleFixture.should_remove_a_from_middle_of_title", "word.{0}.word", func(f *fixtureCheck) {
		for _, format := range []string{"word.{0}.word", "word {0} word", "word-{0}-word"} {
			input := strings.ReplaceAll(format, "{0}", "a")
			wantEqual(f, input, cleanTitle(f.s, input), "wordword")
		}
	})
}

func TestNotRemoveCommonWordsInTheMiddleOfWord(t *testing.T) {
	for _, tc := range []struct {
		word string
	}{
		{"the"},
		{"and"},
		{"or"},
		{"a"},
		{"an"},
		{"of"},
	} {
		runFixture(t, "NormalizeSeriesTitleFixture.should_not_remove_common_words_in_the_middle_of_word", tc.word, func(f *fixtureCheck) {
			for _, format := range []string{"word.{0}word", "word {0}word", "word-{0}word", "word{0}.word", "word{0}-word", "word{0}-word"} {
				input := strings.ReplaceAll(format, "{0}", tc.word)
				wantEqual(f, input, cleanTitle(f.s, input), "word"+strings.ToLower(tc.word)+"word")
			}
		})
	}
}

func TestNotRemoveFromTheBeginningOfTheTitle(t *testing.T) {
	for _, tc := range []struct {
		parsedSeriesName string
		seriesName       string
	}{
		{"The Series", "theseries"},
		{"The Series Show With Sonarr Dev", "theseriesshowwithsonarrdev"},
		{"The.Series.Show", "theseriesshow"},
	} {
		runFixture(t, "NormalizeSeriesTitleFixture.should_not_remove_from_the_beginning_of_the_title", tc.parsedSeriesName, func(f *fixtureCheck) {
			result := cleanTitle(f.s, tc.parsedSeriesName)
			wantEqual(f, "result", result, tc.seriesName)
		})
	}
}

func TestNotCleanWordFromBeginningOfString(t *testing.T) {
	for _, tc := range []struct {
		word string
	}{
		{"the"},
		{"and"},
		{"or"},
		{"a"},
		{"an"},
		{"of"},
	} {
		runFixture(t, "NormalizeSeriesTitleFixture.should_not_clean_word_from_beginning_of_string", tc.word, func(f *fixtureCheck) {
			for _, format := range []string{"{0}.word.word", "{0}-word-word", "{0} word word"} {
				input := strings.ReplaceAll(format, "{0}", tc.word)
				wantEqual(f, input, cleanTitle(f.s, input), tc.word+"wordword")
			}
		})
	}
}

func TestNotCleanTrailingA(t *testing.T) {
	runFixture(t, "NormalizeSeriesTitleFixture.should_not_clean_trailing_a", "Series Title A", func(f *fixtureCheck) {
		wantEqual(f, "\"Series Title A\".CleanSeriesTitle()", cleanTitle(f.s, "Series Title A"), "seriestitlea")
	})
}

func TestReplacePercentSignWithPercentFollowingNumbers(t *testing.T) {
	for _, tc := range []struct {
		input    string
		expected string
	}{
		{"3%", "3percent"},
		{"Series Top & 100% Coding Developers", "seriestop100percentcodingdevelopers"},
		{"Series Title What's Your F@%king Deal?!", "seriestitlewhatsyourfkingdeal"},
	} {
		runFixture(t, "NormalizeSeriesTitleFixture.should_replace_percent_sign_with_percent_following_numbers", tc.input, func(f *fixtureCheck) {
			wantEqual(f, "input.CleanSeriesTitle()", cleanTitle(f.s, tc.input), tc.expected)
		})
	}
}
