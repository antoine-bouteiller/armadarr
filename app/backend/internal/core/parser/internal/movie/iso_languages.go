package movie

import "strings"

type isoLanguage struct {
	twoLetterCode   string
	countryCode     string
	threeLetterCode string
	englishName     string
	id              int
}

var isoLanguages = []isoLanguage{
	{"en", "", "eng", "English", languageEnglish},
	{"fr", "fr", "fra", "French", languageFrench},
	{"es", "", "spa", "Spanish", languageSpanish},
	{"de", "de", "deu", "German", languageGerman},
	{"it", "", "ita", "Italian", languageItalian},
	{"da", "", "dan", "Danish", languageDanish},
	{"nl", "", "nld", "Dutch", languageDutch},
	{"nl", "be", "nld", "Flemish", languageFlemish},
	{"ja", "", "jpn", "Japanese", languageJapanese},
	{"is", "", "isl", "Icelandic", languageIcelandic},
	{"zh", "cn", "zho", "Chinese", languageChinese},
	{"ru", "", "rus", "Russian", languageRussian},
	{"pl", "", "pol", "Polish", languagePolish},
	{"vi", "", "vie", "Vietnamese", languageVietnamese},
	{"sv", "", "swe", "Swedish", languageSwedish},
	{"no", "", "nor", "Norwegian", languageNorwegian},
	{"nb", "", "nob", "Norwegian Bokmal", languageNorwegian},
	{"fi", "", "fin", "Finnish", languageFinnish},
	{"tr", "", "tur", "Turkish", languageTurkish},
	{"pt", "pt", "por", "Portuguese", languagePortuguese},
	{"el", "", "ell", "Greek", languageGreek},
	{"ko", "", "kor", "Korean", languageKorean},
	{"hu", "", "hun", "Hungarian", languageHungarian},
	{"he", "", "heb", "Hebrew", languageHebrew},
	{"cs", "", "ces", "Czech", languageCzech},
	{"hi", "", "hin", "Hindi", languageHindi},
	{"th", "", "tha", "Thai", languageThai},
	{"bg", "", "bul", "Bulgarian", languageBulgarian},
	{"ro", "", "ron", "Romanian", languageRomanian},
	{"pt", "br", "", "Portuguese (Brazil)", languagePortugueseBR},
	{"ar", "", "ara", "Arabic", languageArabic},
	{"uk", "", "ukr", "Ukrainian", languageUkrainian},
	{"fa", "", "fas", "Persian", languagePersian},
	{"bn", "", "ben", "Bengali", languageBengali},
	{"lt", "", "lit", "Lithuanian", languageLithuanian},
	{"sk", "", "slk", "Slovak", languageSlovak},
	{"lv", "", "lav", "Latvian", languageLatvian},
	{"es", "mx", "spa", "Spanish (Latino)", languageSpanishLatino},
	{"ca", "", "cat", "Catalan", languageCatalan},
	{"hr", "", "hrv", "Croatian", languageCroatian},
	{"sr", "", "srp", "Serbian", languageSerbian},
	{"bs", "", "bos", "Bosnian", languageBosnian},
	{"et", "", "est", "Estonian", languageEstonian},
	{"ta", "", "tam", "Tamil", languageTamil},
	{"id", "", "ind", "Indonesian", languageIndonesian},
	{"te", "", "tel", "Telugu", languageTelugu},
	{"mk", "", "mkd", "Macedonian", languageMacedonian},
	{"sl", "", "slv", "Slovenian", languageSlovenian},
	{"ml", "", "mal", "Malayalam", languageMalayalam},
	{"kn", "", "kan", "Kannada", languageKannada},
	{"sq", "", "sqi", "Albanian", languageAlbanian},
	{"af", "", "afr", "Afrikaans", languageAfrikaans},
	{"mr", "", "mar", "Marathi", languageMarathi},
	{"tl", "", "tgl", "Tagalog", languageTagalog},
	{"ur", "", "urd", "Urdu", languageUrdu},
	{"rm", "", "roh", "Romansh", languageRomansh},
	{"mn", "", "mon", "Mongolian", languageMongolian},
	{"ka", "", "kat", "Georgian", languageGeorgian},
	{"ga", "", "gle", "Irish", languageIrish},
}

var iso639BTMap = map[string]string{
	"alb": "sqi",
	"arm": "hye",
	"baq": "eus",
	"bur": "mya",
	"chi": "zho",
	"cze": "ces",
	"dut": "nld",
	"fre": "fra",
	"geo": "kat",
	"ger": "deu",
	"gre": "ell",
	"gsw": "deu",
	"ice": "isl",
	"mac": "mkd",
	"mao": "mri",
	"may": "msa",
	"per": "fas",
	"rum": "ron",
	"slo": "slk",
	"tib": "bod",
	"wel": "cym",
	"khk": "mon",
	"mvf": "mon",
}

func findISOLanguage(code string) *isoLanguage {
	if code == "cn" {
		return isoLanguageForID(languageChinese)
	}
	parts := strings.Split(code, "-")
	language := strings.ToLower(parts[0])
	switch len(language) {
	case 2:
		country := ""
		if len(parts) > 1 {
			country = strings.ToLower(parts[1])
		}
		var fallback *isoLanguage
		for _, candidate := range isoLanguages {
			if candidate.twoLetterCode != language {
				continue
			}
			if len(parts) == 1 || candidate.countryCode == country {
				return &candidate
			}
			if fallback == nil && candidate.countryCode == "" {
				fallback = &candidate
			}
		}
		return fallback
	case 3:
		if mapped, ok := iso639BTMap[language]; ok {
			language = mapped
		}
		for _, l := range isoLanguages {
			if l.threeLetterCode == language {
				return &l
			}
		}
	}
	return nil
}

// LanguageCode returns the ISO 639-1 base code for a Radarr language ID.
func LanguageCode(id int) string {
	if l := isoLanguageForID(id); l != nil {
		return l.twoLetterCode
	}
	return ""
}

func isoLanguageForID(id int) *isoLanguage {
	for _, l := range isoLanguages {
		if l.id == id {
			return &l
		}
	}
	return nil
}
