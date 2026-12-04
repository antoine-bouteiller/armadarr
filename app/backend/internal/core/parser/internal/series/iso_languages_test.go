package series

import (
	"testing"
)

func TestReturnIsoLanguageForEnglish(t *testing.T) {
	for _, c := range []struct {
		isoCode string
	}{
		{"en"},
		{"eng"},
		{"en-US"},
		{"en-GB"},
	} {
		runFixture(t, "IsoLanguagesFixture.should_return_iso_language_for_English", c.isoCode, func(f *fixtureCheck) {
			result, ok := findISO(c.isoCode)
			wantEqual(f, "ISO code found", ok, true)
			wantEqual(f, "Language", result.language, langEnglish)
		})
	}
}

func TestUnknownOrInvalidCodeShouldReturnNull(t *testing.T) {
	for _, c := range []struct {
		isoCode string
	}{
		{"enus"},
		{"enusa"},
		{"wo"},
		{"fr-CA"},
	} {
		runFixture(t, "IsoLanguagesFixture.unknown_or_invalid_code_should_return_null", c.isoCode, func(f *fixtureCheck) {
			_, ok := findISO(c.isoCode)
			wantEqual(f, "parse success", ok, false)
		})
	}
}

func TestReturnPortuguese(t *testing.T) {
	for _, c := range []struct {
		isoCode string
	}{
		{"pt"},
		{"por"},
		{"pt-PT"},
	} {
		runFixture(t, "IsoLanguagesFixture.should_return_portuguese", c.isoCode, func(f *fixtureCheck) {
			result, ok := findISO(c.isoCode)
			wantEqual(f, "ISO code found", ok, true)
			wantEqual(f, "Language", result.language, langPortuguese)
		})
	}
}

func TestNotReturnPortuguese(t *testing.T) {
	for _, c := range []struct {
		isoCode string
	}{
		{"de-AU"},
	} {
		runFixture(t, "IsoLanguagesFixture.should_not_return_portuguese", c.isoCode, func(f *fixtureCheck) {
			_, ok := findISO(c.isoCode)
			wantEqual(f, "parse success", ok, false)
		})
	}
}

func TestLookupCzeViaAlternateIsoCodeMapping(t *testing.T) {
	for _, c := range []struct {
		isoCode string
	}{
		{"cze"},
	} {
		runFixture(t, "IsoLanguagesFixture.should_lookup_cze_via_alternate_iso_code_mapping", c.isoCode, func(f *fixtureCheck) {
			result, ok := findISO(c.isoCode)
			wantEqual(f, "ISO code found", ok, true)
			wantEqual(f, "Language", result.language, langCzech)
		})
	}
}

func TestReturnUrdu(t *testing.T) {
	for _, c := range []struct {
		isoCode string
	}{
		{"ur"},
		{"urd"},
		{"ur-PK"},
	} {
		runFixture(t, "IsoLanguagesFixture.should_return_urdu", c.isoCode, func(f *fixtureCheck) {
			result, ok := findISO(c.isoCode)
			wantEqual(f, "ISO code found", ok, true)
			wantEqual(f, "Language", result.language, langUrdu)
		})
	}
}

func TestReturnRomansh(t *testing.T) {
	for _, c := range []struct {
		isoCode string
	}{
		{"rm"},
		{"roh"},
		{"rm-CH"},
	} {
		runFixture(t, "IsoLanguagesFixture.should_return_romansh", c.isoCode, func(f *fixtureCheck) {
			result, ok := findISO(c.isoCode)
			wantEqual(f, "ISO code found", ok, true)
			wantEqual(f, "Language", result.language, langRomansh)
		})
	}
}

func TestReturnGeorgian(t *testing.T) {
	for _, c := range []struct {
		isoCode string
	}{
		{"ka"},
		{"geo"},
		{"kat"},
		{"ka-GE"},
	} {
		runFixture(t, "IsoLanguagesFixture.should_return_georgian", c.isoCode, func(f *fixtureCheck) {
			result, ok := findISO(c.isoCode)
			wantEqual(f, "ISO code found", ok, true)
			wantEqual(f, "Language", result.language, langGeorgian)
		})
	}
}

func TestReturnIrish(t *testing.T) {
	for _, c := range []struct {
		isoCode string
	}{
		{"ga"},
		{"gle"},
		{"ga-IE"},
	} {
		runFixture(t, "IsoLanguagesFixture.should_return_irish", c.isoCode, func(f *fixtureCheck) {
			result, ok := findISO(c.isoCode)
			wantEqual(f, "ISO code found", ok, true)
			wantEqual(f, "Language", result.language, langIrish)
		})
	}
}

func TestFindIsoLanguageRegardlessOfCulture(t *testing.T) {
	for _, c := range []struct {
		isoCode      string
		languageName string
	}{
		{"IT", "Italian"},
		{"ITA", "Italian"},
		{"ID", "Indonesian"},
	} {
		runFixture(t, "IsoLanguagesFixture.should_find_iso_language_regardless_of_culture", c.isoCode, func(f *fixtureCheck) {
			result, ok := findISO(c.isoCode)
			wantEqual(f, "ISO code found", ok, true)
			wantEqual(f, "Language", result.language, languageID(c.languageName))
		})
	}
}

func TestFindISOByName(t *testing.T) {
	const input = "pOrTuGuEsE (bRaZiL)"
	want := isoLanguage{"pt", "br", "por", langPortugueseBrazil}
	if got, ok := findISOByName(input); !ok || got != want {
		t.Fatalf("ISO lookup %q: got %+v, found=%v; want %+v", input, got, ok, want)
	}
}
