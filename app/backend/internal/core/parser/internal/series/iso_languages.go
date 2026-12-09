package series

import "strings"

const (
	langUnknown          = 0
	langEnglish          = 1
	langFrench           = 2
	langSpanish          = 3
	langGerman           = 4
	langItalian          = 5
	langDanish           = 6
	langDutch            = 7
	langJapanese         = 8
	langIcelandic        = 9
	langChinese          = 10
	langRussian          = 11
	langPolish           = 12
	langVietnamese       = 13
	langSwedish          = 14
	langNorwegian        = 15
	langFinnish          = 16
	langTurkish          = 17
	langPortuguese       = 18
	langFlemish          = 19
	langGreek            = 20
	langKorean           = 21
	langHungarian        = 22
	langHebrew           = 23
	langLithuanian       = 24
	langCzech            = 25
	langArabic           = 26
	langHindi            = 27
	langBulgarian        = 28
	langMalayalam        = 29
	langUkrainian        = 30
	langSlovak           = 31
	langThai             = 32
	langPortugueseBrazil = 33
	langSpanishLatino    = 34
	langRomanian         = 35
	langLatvian          = 36
	langPersian          = 37
	langCatalan          = 38
	langCroatian         = 39
	langSerbian          = 40
	langBosnian          = 41
	langEstonian         = 42
	langTamil            = 43
	langIndonesian       = 44
	langMacedonian       = 45
	langSlovenian        = 46
	langAzerbaijani      = 47
	langUzbek            = 48
	langMalay            = 49
	langUrdu             = 50
	langRomansh          = 51
	langGeorgian         = 52
	langIrish            = 53
	langOriginal         = -2
)

var languageNames = map[int]string{
	langUnknown:          "Unknown",
	langEnglish:          "English",
	langFrench:           "French",
	langSpanish:          "Spanish",
	langGerman:           "German",
	langItalian:          "Italian",
	langDanish:           "Danish",
	langDutch:            "Dutch",
	langJapanese:         "Japanese",
	langIcelandic:        "Icelandic",
	langChinese:          "Chinese",
	langRussian:          "Russian",
	langPolish:           "Polish",
	langVietnamese:       "Vietnamese",
	langSwedish:          "Swedish",
	langNorwegian:        "Norwegian",
	langFinnish:          "Finnish",
	langTurkish:          "Turkish",
	langPortuguese:       "Portuguese",
	langFlemish:          "Flemish",
	langGreek:            "Greek",
	langKorean:           "Korean",
	langHungarian:        "Hungarian",
	langHebrew:           "Hebrew",
	langLithuanian:       "Lithuanian",
	langCzech:            "Czech",
	langArabic:           "Arabic",
	langHindi:            "Hindi",
	langBulgarian:        "Bulgarian",
	langMalayalam:        "Malayalam",
	langUkrainian:        "Ukrainian",
	langSlovak:           "Slovak",
	langThai:             "Thai",
	langPortugueseBrazil: "Portuguese (Brazil)",
	langSpanishLatino:    "Spanish (Latino)",
	langRomanian:         "Romanian",
	langLatvian:          "Latvian",
	langPersian:          "Persian",
	langCatalan:          "Catalan",
	langCroatian:         "Croatian",
	langSerbian:          "Serbian",
	langBosnian:          "Bosnian",
	langEstonian:         "Estonian",
	langTamil:            "Tamil",
	langIndonesian:       "Indonesian",
	langMacedonian:       "Macedonian",
	langSlovenian:        "Slovenian",
	langAzerbaijani:      "Azerbaijani",
	langUzbek:            "Uzbek",
	langMalay:            "Malay",
	langUrdu:             "Urdu",
	langRomansh:          "Romansh",
	langGeorgian:         "Georgian",
	langIrish:            "Irish",
	langOriginal:         "Original",
}

type isoLanguage struct {
	twoLetterCode   string
	countryCode     string
	threeLetterCode string
	language        int
}

var isoLanguages = []isoLanguage{
	{"en", "", "eng", langEnglish},
	{"fr", "fr", "fra", langFrench},
	{"es", "", "spa", langSpanish},
	{"de", "de", "deu", langGerman},
	{"it", "", "ita", langItalian},
	{"da", "", "dan", langDanish},
	{"nl", "", "nld", langDutch},
	{"ja", "", "jpn", langJapanese},
	{"is", "", "isl", langIcelandic},
	{"zh", "cn", "zho", langChinese},
	{"ru", "", "rus", langRussian},
	{"pl", "", "pol", langPolish},
	{"vi", "", "vie", langVietnamese},
	{"sv", "", "swe", langSwedish},
	{"no", "", "nor", langNorwegian},
	{"nb", "", "nob", langNorwegian},
	{"fi", "", "fin", langFinnish},
	{"tr", "", "tur", langTurkish},
	{"pt", "pt", "por", langPortuguese},
	{"nl", "", "nld", langFlemish},
	{"el", "", "ell", langGreek},
	{"ko", "", "kor", langKorean},
	{"hu", "", "hun", langHungarian},
	{"he", "", "heb", langHebrew},
	{"lt", "", "lit", langLithuanian},
	{"cs", "", "ces", langCzech},
	{"ar", "", "ara", langArabic},
	{"hi", "", "hin", langHindi},
	{"bg", "", "bul", langBulgarian},
	{"ml", "", "mal", langMalayalam},
	{"uk", "", "ukr", langUkrainian},
	{"sk", "", "slk", langSlovak},
	{"th", "th", "tha", langThai},
	{"pt", "br", "por", langPortugueseBrazil},
	{"es", "mx", "spa", langSpanishLatino},
	{"ro", "", "ron", langRomanian},
	{"lv", "", "lav", langLatvian},
	{"fa", "", "fas", langPersian},
	{"ca", "", "cat", langCatalan},
	{"hr", "", "hrv", langCroatian},
	{"sr", "", "srp", langSerbian},
	{"bs", "", "bos", langBosnian},
	{"et", "", "est", langEstonian},
	{"ta", "", "tam", langTamil},
	{"id", "", "ind", langIndonesian},
	{"mk", "", "mkd", langMacedonian},
	{"sl", "", "slv", langSlovenian},
	{"az", "", "aze", langAzerbaijani},
	{"uz", "", "uzb", langUzbek},
	{"ms", "", "msa", langMalay},
	{"ur", "", "urd", langUrdu},
	{"rm", "", "roh", langRomansh},
	{"ka", "", "kat", langGeorgian},
	{"ga", "", "gle", langIrish},
}

var alternateIsoCodeMappings = map[string]int{
	"cze":  langCzech,
	"dut":  langDutch,
	"mac":  langMacedonian,
	"rum":  langRomanian,
	"yue":  langChinese,
	"zhtw": langChinese,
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
}

func findISO(code string) (isoLanguage, bool) {
	parts := strings.Split(code, "-")
	lang := lowerInvariant(parts[0])
	if len(lang) == 2 {
		if len(parts) == 1 {
			for _, l := range isoLanguages {
				if l.twoLetterCode == lang {
					return l, true
				}
			}
		} else {
			country := lowerInvariant(parts[1])
			for _, l := range isoLanguages {
				if l.twoLetterCode == lang && l.countryCode == country {
					return l, true
				}
			}
			for _, l := range isoLanguages {
				if l.twoLetterCode == lang && l.countryCode == "" {
					return l, true
				}
			}
		}
	} else if alternate, ok := alternateIsoCodeMappings[code]; ok {
		return getISO(alternate)
	} else if len(lang) == 3 {
		if mapped, ok := iso639BTMap[lang]; ok {
			lang = mapped
		}
		for _, l := range isoLanguages {
			if l.threeLetterCode == lang {
				return l, true
			}
		}
	}
	return isoLanguage{}, false
}

// LanguageCode returns the ISO 639-1 base code for a Sonarr language ID.
func LanguageCode(id int) string {
	l, _ := getISO(id)
	return l.twoLetterCode
}

func getISO(language int) (isoLanguage, bool) {
	for _, l := range isoLanguages {
		if l.language == language {
			return l, true
		}
	}
	return isoLanguage{}, false
}

func findISOByName(name string) (isoLanguage, bool) {
	for _, l := range isoLanguages {
		if strings.EqualFold(languageNames[l.language], name) {
			return l, true
		}
	}
	return isoLanguage{}, false
}
