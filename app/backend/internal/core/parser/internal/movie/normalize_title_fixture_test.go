package movie

import (
	"strings"
	"testing"
)

func TestCleansMovieTitle(t *testing.T) {
	runFixtureValues(t, "NormalizeTitleFixture.should_normalize_series_title", []fixtureValue[string]{
		{"Conan", "conan"},
		{"Castle (2009)", "castle2009"},
		{"Parenthood.2010", "parenthood2010"},
		{"Law_and_Order_SVU", "lawordersvu"},
	}, assertCleanTitle)
}

func TestRemovesSpecialCharactersAndCasing(t *testing.T) {
	runFixtureValues(t, "NormalizeTitleFixture.should_remove_special_characters_and_casing", []fixtureValue[string]{
		{"CaPitAl", "capital"},
		{"peri.od", "period"},
		{"this.^&%^**$%@#$!That", "thisthat"},
		{"test/test", "testtest"},
		{"90210", "90210"},
		{"24", "24"},
		{"I'm a cyborg, but that's OK", "imcyborgbutthatsok"},
		{"Im a cyborg, but thats ok", "imcyborgbutthatsok"},
		{"Test: Something à Deux", "testsomethingdeux"},
		{"Parler à", "parlera"},
	}, assertCleanTitle)
}

func TestRemovesCommonWordsFromMiddleOfTitle(t *testing.T) {
	runFixtureInputs(t, "NormalizeTitleFixture.should_remove_common_words_from_middle_of_title", []string{
		"the",
		"and",
		"or",
		"an",
		"of",
	}, assertCleanTitleFormats([]string{"word.%s.word", "word %s word", "word-%s-word"}, func(_ string) string { return "wordword" }))
}

func TestNotRemoveCommonWordsFromEndOfTitle(t *testing.T) {
	runFixtureInputs(t, "NormalizeTitleFixture.should_not_remove_common_words_from_end_of_title", []string{
		"the",
		"and",
		"or",
		"an",
		"of",
	}, assertCleanTitleFormats([]string{"word.word.%s", "word-word-%s", "word-word %s"}, func(word string) string { return "wordword" + strings.ToLower(word) }))
}

func TestRemovesAFromMiddleOfTitle(t *testing.T) {
	runFixtureInputs(t, "NormalizeTitleFixture.should_remove_a_from_middle_of_title", []string{
		"a",
	}, assertCleanTitleFormats([]string{"word.%s.word", "word %s word", "word-%s-word"}, func(_ string) string { return "wordword" }))
}

func TestNotRemoveAWhenAtStartOfAcronym(t *testing.T) {
	runFixtureInputs(t, "NormalizeTitleFixture.should_not_remove_a_when_at_start_of_acronym", []string{
		"a",
	}, assertCleanTitleFormats([]string{"word.%s.N.K.L.E.word", "word %s N K L E word", "word-%s-N-K-L-E-word"}, func(_ string) string { return "wordankleword" }))
}

func TestNotRemoveAWhenAtEndOfAcronym(t *testing.T) {
	runFixtureInputs(t, "NormalizeTitleFixture.should_not_remove_a_when_at_end_of_acronym", []string{
		"a",
	}, assertCleanTitleFormats([]string{"word.N.K.L.E.%s.word", "word N K L E %s word", "word-N-K-L-E-%s-word"}, func(_ string) string { return "wordnkleaword" }))
}

func TestNotRemoveCommonWordsInTheMiddleOfWord(t *testing.T) {
	runFixtureInputs(t, "NormalizeTitleFixture.should_not_remove_common_words_in_the_middle_of_word", []string{
		"the",
		"and",
		"or",
		"a",
		"an",
		"of",
	}, assertCleanTitleFormats([]string{"word.%sword", "word %sword", "word-%sword", "word%s.word", "word%s-word", "word%s-word"}, func(word string) string { return "word" + strings.ToLower(word) + "word" }))
}

func TestNotRemoveFromTheBeginningOfTheTitle(t *testing.T) {
	runFixtureValues(t, "NormalizeTitleFixture.should_not_remove_from_the_beginning_of_the_title", []fixtureValue[string]{
		{"The Office", "theoffice"},
		{"The Tonight Show With Jay Leno", "thetonightshowwithjayleno"},
		{"The.Daily.Show", "thedailyshow"},
	}, assertCleanTitle)
}

func TestNotCleanWordFromBeginningOfString(t *testing.T) {
	runFixtureInputs(t, "NormalizeTitleFixture.should_not_clean_word_from_beginning_of_string", []string{
		"the",
		"and",
		"or",
		"a",
		"an",
		"of",
	}, assertCleanTitleFormats([]string{"%s.word.word", "%s-word-word", "%s word word"}, func(word string) string { return word + "wordword" }))
}

func TestNotCleanTrailingA(t *testing.T) {
	runFixtureValues(t, "NormalizeTitleFixture.should_not_clean_trailing_a", []fixtureValue[string]{
		{"Tokyo Ghoul A", "tokyoghoula"},
	}, assertCleanTitle)
}
