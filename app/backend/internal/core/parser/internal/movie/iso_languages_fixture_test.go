package movie

import (
	"testing"
)

func TestReturnsIsoLanguageForEnglish(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_iso_language_for_English", []string{
		"en",
		"eng",
		"en-US",
		"en-GB",
	}, assertISOLanguage(1))
}

func TestUnknownOrInvalidCodeShouldReturnNull(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.unknown_or_invalid_code_should_return_null", []string{
		"enus",
		"enusa",
		"wo",
		"fr-CA",
	}, assertISOLanguage(-1))
}

func TestReturnsPortuguese(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_portuguese", []string{
		"pt",
		"por",
		"pt-PT",
	}, assertISOLanguage(18))
}

func TestNotReturnPortuguese(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_not_return_portuguese", []string{
		"de-AU",
	}, assertISOLanguage(-1))
}

func TestReturnsTelugu(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_telugu", []string{
		"te",
		"tel",
		"te-IN",
	}, assertISOLanguage(45))
}

func TestReturnsAfrikaans(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_afrikaans", []string{
		"af",
		"afr",
		"af-ZA",
	}, assertISOLanguage(51))
}

func TestReturnsMarathi(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_marathi", []string{
		"mr",
		"mar",
		"mr-IN",
	}, assertISOLanguage(52))
}

func TestReturnsTagalog(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_tagalog", []string{
		"tl",
		"tgl",
		"tl-PH",
	}, assertISOLanguage(53))
}

func TestReturnsUrdu(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_urdu", []string{
		"ur",
		"urd",
		"ur-PK",
	}, assertISOLanguage(54))
}

func TestReturnsRomansh(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_romansh", []string{
		"rm",
		"roh",
		"rm-CH",
	}, assertISOLanguage(55))
}

func TestReturnsMongolian(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_mongolian", []string{
		"mn",
		"mon",
		"khk",
		"mvf",
		"mn-Cyrl",
	}, assertISOLanguage(56))
}

func TestReturnsBengali(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_bengali", []string{
		"bn",
		"ben",
		"bn-BD",
		"bn-IN",
	}, assertISOLanguage(34))
}

func TestReturnsGeorgian(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_georgian", []string{
		"ka",
		"geo",
		"kat",
		"ka-GE",
	}, assertISOLanguage(57))
}

func TestReturnsIrish(t *testing.T) {
	runFixtureInputs(t, "IsoLanguagesFixture.should_return_irish", []string{
		"ga",
		"gle",
		"ga-IE",
	}, assertISOLanguage(58))
}
