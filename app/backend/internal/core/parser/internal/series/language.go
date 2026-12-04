package series

import (
	"path"
	"slices"
	"strings"

	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

var languageWords = []struct {
	words []string
	id    int
}{
	{[]string{"spanish"}, langSpanish},
	{[]string{"danish"}, langDanish},
	{[]string{"dutch"}, langDutch},
	{[]string{"japanese"}, langJapanese},
	{[]string{"icelandic"}, langIcelandic},
	{[]string{"mandarin", "cantonese", "chinese"}, langChinese},
	{[]string{"korean"}, langKorean},
	{[]string{"russian"}, langRussian},
	{[]string{"polish"}, langPolish},
	{[]string{"vietnamese"}, langVietnamese},
	{[]string{"swedish"}, langSwedish},
	{[]string{"norwegian"}, langNorwegian},
	{[]string{"finnish"}, langFinnish},
	{[]string{"turkish"}, langTurkish},
	{[]string{"portuguese"}, langPortuguese},
	{[]string{"hungarian"}, langHungarian},
	{[]string{"hebrew"}, langHebrew},
	{[]string{"arabic"}, langArabic},
	{[]string{"hindi"}, langHindi},
	{[]string{"malayalam"}, langMalayalam},
	{[]string{"ukrainian"}, langUkrainian},
	{[]string{"bulgarian"}, langBulgarian},
	{[]string{"slovak"}, langSlovak},
	{[]string{"brazilian", "dublado"}, langPortugueseBrazil},
	{[]string{"latino"}, langSpanishLatino},
	{[]string{"latvian"}, langLatvian},
	{[]string{"azerbaijani", "azerbaijan"}, langAzerbaijani},
	{[]string{"uzbek", "uzbekistan"}, langUzbek},
}

type languageGroup struct {
	group string
	id    int
}

var caseSensitiveLanguageGroups = []languageGroup{
	{"lithuanian", langLithuanian},
	{"czech", langCzech},
	{"polish", langPolish},
	{"bulgarian", langBulgarian},
	{"slovak", langSlovak},
	{"german", langGerman},
}

var languageGroups = []languageGroup{
	{"english", langEnglish},
	{"italian", langItalian},
	{"german", langGerman},
	{"flemish", langFlemish},
	{"greek", langGreek},
	{"french", langFrench},
	{"russian", langRussian},
	{"dutch", langDutch},
	{"hungarian", langHungarian},
	{"hebrew", langHebrew},
	{"polish", langPolish},
	{"chinese", langChinese},
	{"bulgarian", langBulgarian},
	{"ukrainian", langUkrainian},
	{"spanish", langSpanish},
	{"thai", langThai},
	{"romanian", langRomanian},
	{"catalan", langCatalan},
	{"latvian", langLatvian},
	{"turkish", langTurkish},
	{"urdu", langUrdu},
	{"romansh", langRomansh},
	{"georgian", langGeorgian},
	{"irish", langIrish},
	{"japanese", langJapanese},
	{"portuguese", langPortuguese},
	{"original", langOriginal},
}

func parseLanguages(session *rx.Session, title string) []int {
	for _, re := range cleanLanguageTitleRegex {
		if re.TryReplace(session, &title) {
			break
		}
	}
	lower := lowerInvariant(title)
	var languages []int
	for _, row := range languageWords {
		for _, word := range row.words {
			if strings.Contains(lower, word) {
				languages = append(languages, row.id)
				break
			}
		}
	}
	languages = appendMatchedLanguages(languages, session.Match(caseSensitiveLanguageRegex, title), caseSensitiveLanguageGroups)
	for _, m := range session.Matches(languageRegex, title) {
		languages = appendMatchedLanguages(languages, m, languageGroups)
	}
	if strings.Contains(lower, "english") {
		languages = append(languages, langEnglish)
	}
	if len(languages) == 0 {
		return []int{langUnknown}
	}
	if len(languages) == 1 && languages[0] == langGerman {
		if session.IsMatch(germanDualLanguageRegex, title) {
			languages = append(languages, langOriginal)
		} else if session.IsMatch(germanMultiLanguageRegex, title) {
			languages = append(languages, langOriginal, langEnglish)
		}
	}
	out := languages[:0]
	for _, id := range languages {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func appendMatchedLanguages(out []int, m *regexp2.Match, groups []languageGroup) []int {
	for _, g := range groups {
		if groupFound(m, g.group) {
			out = append(out, g.id)
		}
	}
	return out
}

func subtitleFilename(name string) string {
	base := path.Base(name)
	return strings.TrimSuffix(base, path.Ext(base))
}

func parseSubtitleLanguage(s *rx.Session, filename string) int {
	name := subtitleFilename(filename)
	if m := s.Match(subtitleLanguageRegex, name); m != nil {
		iso, _ := findISO(lowerInvariant(rx.Group(m, "iso_code")))
		return iso.language
	}
	lower := lowerInvariant(name)
	for id := langUnknown; id <= langIrish; id++ {
		if strings.HasSuffix(lower, lowerInvariant(languageNames[id])) {
			return id
		}
	}
	if strings.HasSuffix(lower, lowerInvariant(languageNames[langOriginal])) {
		return langOriginal
	}
	return langUnknown
}

type subtitleInfo struct {
	titleFirst   bool
	languageTags []string
	rawTitle     *string
	title        *string
	language     int
	copy         int
}

func parseSubtitleLanguageInformation(session *rx.Session, filename string) subtitleInfo {
	name := subtitleFilename(filename)
	match := session.Match(subtitleLanguageTitleRegex, name)
	if !groupFound(match, "title") || len(rx.Captures(match, "iso_code")) != 1 {
		var tags []string
		if m := session.Match(subtitleLanguageRegex, name); m != nil {
			tags = lowerTags(rx.Captures(m, "tags"))
		}
		return subtitleInfo{languageTags: tags, language: parseSubtitleLanguage(session, filename)}
	}
	iso, _ := findISO(lowerInvariant(rx.Group(match, "iso_code")))
	tags1 := rx.Captures(match, "tags1")
	rawTitle := rx.Group(match, "title")
	result := subtitleInfo{
		titleFirst:   len(tags1) == 0,
		languageTags: lowerTags(append(tags1, rx.Captures(match, "tags2")...)),
		rawTitle:     &rawTitle,
		title:        &rawTitle,
		language:     iso.language,
	}
	if match := session.Match(subtitleTitleRegex, rawTitle); match != nil {
		result.title = nil
		if rx.Success(match, "title") {
			title := rx.Group(match, "title")
			result.title = &title
		}
		result.copy, _ = parseInt(rx.Group(match, "copy"))
	}
	return result
}

func lowerTags(tags []string) []string {
	out := tags[:0]
	for _, tag := range tags {
		if tag != "" {
			out = append(out, lowerInvariant(tag))
		}
	}
	return out
}
