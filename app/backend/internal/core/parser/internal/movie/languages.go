package movie

import (
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

const (
	languageUnknown       = 0
	languageEnglish       = 1
	languageFrench        = 2
	languageSpanish       = 3
	languageGerman        = 4
	languageItalian       = 5
	languageDanish        = 6
	languageDutch         = 7
	languageJapanese      = 8
	languageIcelandic     = 9
	languageChinese       = 10
	languageRussian       = 11
	languagePolish        = 12
	languageVietnamese    = 13
	languageSwedish       = 14
	languageNorwegian     = 15
	languageFinnish       = 16
	languageTurkish       = 17
	languagePortuguese    = 18
	languageFlemish       = 19
	languageGreek         = 20
	languageKorean        = 21
	languageHungarian     = 22
	languageHebrew        = 23
	languageLithuanian    = 24
	languageCzech         = 25
	languageHindi         = 26
	languageRomanian      = 27
	languageThai          = 28
	languageBulgarian     = 29
	languagePortugueseBR  = 30
	languageArabic        = 31
	languageUkrainian     = 32
	languagePersian       = 33
	languageBengali       = 34
	languageSlovak        = 35
	languageLatvian       = 36
	languageSpanishLatino = 37
	languageCatalan       = 38
	languageCroatian      = 39
	languageSerbian       = 40
	languageBosnian       = 41
	languageEstonian      = 42
	languageTamil         = 43
	languageIndonesian    = 44
	languageTelugu        = 45
	languageMacedonian    = 46
	languageSlovenian     = 47
	languageMalayalam     = 48
	languageKannada       = 49
	languageAlbanian      = 50
	languageAfrikaans     = 51
	languageMarathi       = 52
	languageTagalog       = 53
	languageUrdu          = 54
	languageRomansh       = 55
	languageMongolian     = 56
	languageGeorgian      = 57
	languageIrish         = 58
	languageAny           = -1
	languageOriginal      = -2
)

var languageNames = map[int]string{
	languageUnknown:       "Unknown",
	languageEnglish:       "English",
	languageFrench:        "French",
	languageSpanish:       "Spanish",
	languageGerman:        "German",
	languageItalian:       "Italian",
	languageDanish:        "Danish",
	languageDutch:         "Dutch",
	languageJapanese:      "Japanese",
	languageIcelandic:     "Icelandic",
	languageChinese:       "Chinese",
	languageRussian:       "Russian",
	languagePolish:        "Polish",
	languageVietnamese:    "Vietnamese",
	languageSwedish:       "Swedish",
	languageNorwegian:     "Norwegian",
	languageFinnish:       "Finnish",
	languageTurkish:       "Turkish",
	languagePortuguese:    "Portuguese",
	languageFlemish:       "Flemish",
	languageGreek:         "Greek",
	languageKorean:        "Korean",
	languageHungarian:     "Hungarian",
	languageHebrew:        "Hebrew",
	languageLithuanian:    "Lithuanian",
	languageCzech:         "Czech",
	languageHindi:         "Hindi",
	languageRomanian:      "Romanian",
	languageThai:          "Thai",
	languageBulgarian:     "Bulgarian",
	languagePortugueseBR:  "Portuguese (Brazil)",
	languageArabic:        "Arabic",
	languageUkrainian:     "Ukrainian",
	languagePersian:       "Persian",
	languageBengali:       "Bengali",
	languageSlovak:        "Slovak",
	languageLatvian:       "Latvian",
	languageSpanishLatino: "Spanish (Latino)",
	languageCatalan:       "Catalan",
	languageCroatian:      "Croatian",
	languageSerbian:       "Serbian",
	languageBosnian:       "Bosnian",
	languageEstonian:      "Estonian",
	languageTamil:         "Tamil",
	languageIndonesian:    "Indonesian",
	languageTelugu:        "Telugu",
	languageMacedonian:    "Macedonian",
	languageSlovenian:     "Slovenian",
	languageMalayalam:     "Malayalam",
	languageKannada:       "Kannada",
	languageAlbanian:      "Albanian",
	languageAfrikaans:     "Afrikaans",
	languageMarathi:       "Marathi",
	languageTagalog:       "Tagalog",
	languageUrdu:          "Urdu",
	languageRomansh:       "Romansh",
	languageMongolian:     "Mongolian",
	languageGeorgian:      "Georgian",
	languageIrish:         "Irish",
	languageAny:           "Any",
	languageOriginal:      "Original",
}

var fullLanguageWords = []struct {
	id    int
	words []string
}{
	{languageEnglish, []string{strings.ToLower(languageNames[languageEnglish])}},
	{languageSpanish, []string{strings.ToLower(languageNames[languageSpanish])}},
	{languageDanish, []string{strings.ToLower(languageNames[languageDanish])}},
	{languageDutch, []string{strings.ToLower(languageNames[languageDutch])}},
	{languageJapanese, []string{strings.ToLower(languageNames[languageJapanese])}},
	{languageIcelandic, []string{strings.ToLower(languageNames[languageIcelandic])}},
	{languageChinese, []string{"mandarin", "cantonese", strings.ToLower(languageNames[languageChinese])}},
	{languageKorean, []string{strings.ToLower(languageNames[languageKorean])}},
	{languageRussian, []string{strings.ToLower(languageNames[languageRussian])}},
	{languageRomanian, []string{strings.ToLower(languageNames[languageRomanian])}},
	{languageHindi, []string{strings.ToLower(languageNames[languageHindi])}},
	{languageArabic, []string{strings.ToLower(languageNames[languageArabic])}},
	{languageThai, []string{strings.ToLower(languageNames[languageThai])}},
	{languageBulgarian, []string{strings.ToLower(languageNames[languageBulgarian])}},
	{languagePolish, []string{strings.ToLower(languageNames[languagePolish])}},
	{languageVietnamese, []string{strings.ToLower(languageNames[languageVietnamese])}},
	{languageSwedish, []string{strings.ToLower(languageNames[languageSwedish])}},
	{languageNorwegian, []string{strings.ToLower(languageNames[languageNorwegian])}},
	{languageFinnish, []string{strings.ToLower(languageNames[languageFinnish])}},
	{languageTurkish, []string{strings.ToLower(languageNames[languageTurkish])}},
	{languagePortuguese, []string{strings.ToLower(languageNames[languagePortuguese])}},
	{languagePortugueseBR, []string{"brazilian"}},
	{languageHungarian, []string{strings.ToLower(languageNames[languageHungarian])}},
	{languageHebrew, []string{strings.ToLower(languageNames[languageHebrew])}},
	{languageUkrainian, []string{strings.ToLower(languageNames[languageUkrainian])}},
	{languagePersian, []string{strings.ToLower(languageNames[languagePersian])}},
	{languageBengali, []string{strings.ToLower(languageNames[languageBengali])}},
	{languageSlovak, []string{strings.ToLower(languageNames[languageSlovak])}},
	{languageLatvian, []string{strings.ToLower(languageNames[languageLatvian])}},
	{languageSpanishLatino, []string{"latino"}},
	{languageTamil, []string{strings.ToLower(languageNames[languageTamil])}},
	{languageTelugu, []string{strings.ToLower(languageNames[languageTelugu])}},
	{languageMalayalam, []string{strings.ToLower(languageNames[languageMalayalam])}},
	{languageKannada, []string{strings.ToLower(languageNames[languageKannada])}},
	{languageAlbanian, []string{strings.ToLower(languageNames[languageAlbanian])}},
	{languageAfrikaans, []string{strings.ToLower(languageNames[languageAfrikaans])}},
	{languageMarathi, []string{strings.ToLower(languageNames[languageMarathi])}},
	{languageTagalog, []string{strings.ToLower(languageNames[languageTagalog])}},
}

type languageGroup struct {
	group string
	id    int
}

var caseSensitiveLanguageGroups = []languageGroup{
	{"english", languageEnglish},
	{"lithuanian", languageLithuanian},
	{"czech", languageCzech},
	{"polish", languagePolish},
	{"bulgarian", languageBulgarian},
	{"slovak", languageSlovak},
	{"spanish", languageSpanish},
	{"german", languageGerman},
}

var languageGroups = []languageGroup{
	{"english", languageEnglish},
	{"italian", languageItalian},
	{"german", languageGerman},
	{"flemish", languageFlemish},
	{"greek", languageGreek},
	{"french", languageFrench},
	{"russian", languageRussian},
	{"bulgarian", languageBulgarian},
	{"brazilian", languagePortugueseBR},
	{"dutch", languageDutch},
	{"hungarian", languageHungarian},
	{"hebrew", languageHebrew},
	{"polish", languagePolish},
	{"chinese", languageChinese},
	{"spanish", languageSpanish},
	{"catalan", languageCatalan},
	{"ukrainian", languageUkrainian},
	{"latvian", languageLatvian},
	{"romanian", languageRomanian},
	{"telugu", languageTelugu},
	{"vietnamese", languageVietnamese},
	{"japanese", languageJapanese},
	{"korean", languageKorean},
	{"urdu", languageUrdu},
	{"romansh", languageRomansh},
	{"mongolian", languageMongolian},
	{"georgian", languageGeorgian},
	{"irish", languageIrish},
	{"original", languageOriginal},
}

func parseLanguages(session *rx.Session, title string) []int {
	var languages []int
	lower := strings.ToLower(title)
	for _, entry := range fullLanguageWords {
		for _, word := range entry.words {
			if strings.Contains(lower, word) {
				languages = append(languages, entry.id)
				break
			}
		}
	}
	for _, m := range session.Matches(caseSensitiveLanguageRegex, title) {
		for _, entry := range caseSensitiveLanguageGroups {
			if rx.Success(m, entry.group) {
				languages = append(languages, entry.id)
			}
		}
	}
	for _, m := range session.Matches(languageRegex, title) {
		for _, entry := range languageGroups {
			if rx.Success(m, entry.group) {
				languages = append(languages, entry.id)
			}
		}
	}

	if len(languages) == 0 {
		return []int{languageUnknown}
	}
	if len(languages) == 1 && languages[0] == languageGerman {
		if session.IsMatch(germanDualLanguageRegex, title) {
			languages = append(languages, languageOriginal)
		} else if session.IsMatch(germanMultiLanguageRegex, title) {
			languages = append(languages, languageOriginal, languageEnglish)
		}
	}
	distinct := languages[:0]
	seen := make(map[int]bool, len(languages))
	for _, id := range languages {
		if !seen[id] {
			distinct = append(distinct, id)
			seen[id] = true
		}
	}
	return distinct
}
