package library

import (
	"context"
	"fmt"
	"slices"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
)

var languagesKey = settings.JSON[Languages]("library.languages")

// Languages decides each title's languages from its original language. A title whose original
// language is Native is described in Native and wants only forced Native subtitles. Any other
// title is described in Foreign and wants full Foreign subtitles.
type Languages struct {
	Native  string `json:"native"`
	Foreign string `json:"foreign"`
}

// defaultLanguages keeps the English metadata stored before the setting existed.
var defaultLanguages = Languages{Native: "en", Foreign: "en"}

// MetadataLanguage returns the language a title of originalLanguage is described in.
func (l Languages) MetadataLanguage(originalLanguage string) string {
	if originalLanguage == l.Native {
		return l.Native
	}
	return l.Foreign
}

// NativeTMDB returns the TMDB locale for the native language, or empty if unsupported.
func (l Languages) NativeTMDB() string {
	language, _ := lookupMetadataLanguage(l.Native)
	return language.tmdb
}

type providerLanguage struct{ code, tmdb, tvdb string }

// metadataLanguages are the languages the providers are asked in. TMDB takes one region per
// language, so a title shows the name used in that region.
var metadataLanguages = []providerLanguage{
	{"en", "en-US", "eng"},
	{"fr", "fr-FR", "fra"},
	{"de", "de-DE", "deu"},
	{"es", "es-ES", "spa"},
	{"it", "it-IT", "ita"},
	{"nl", "nl-NL", "nld"},
	{"pt", "pt-PT", "por"},
	{"ja", "ja-JP", "jpn"},
	{"ko", "ko-KR", "kor"},
	{"zh", "zh-CN", "zho"},
}

// MetadataLanguages returns the codes Languages accepts, in display order.
func MetadataLanguages() []string {
	codes := make([]string, 0, len(metadataLanguages))
	for _, language := range metadataLanguages {
		codes = append(codes, language.code)
	}
	return codes
}

func lookupMetadataLanguage(code string) (providerLanguage, error) {
	index := slices.IndexFunc(metadataLanguages, func(language providerLanguage) bool { return language.code == code })
	if index < 0 {
		return providerLanguage{}, fmt.Errorf("%w: unsupported metadata language %q", ErrInvalidArgument, code)
	}
	return metadataLanguages[index], nil
}

// Languages returns the stored setting, or English for both when it was never set.
func (l *Library) Languages(ctx context.Context) (Languages, error) {
	languages, err := languagesKey.Get(ctx, l.store.settings)
	if err != nil {
		return Languages{}, err
	}
	if languages == (Languages{}) {
		return defaultLanguages, nil
	}
	return languages, nil
}

// UpdateLanguages stores the setting and, when it changed, requests a metadata refresh run.
func (l *Library) UpdateLanguages(ctx context.Context, languages Languages) error {
	for _, code := range []string{languages.Native, languages.Foreign} {
		if _, err := lookupMetadataLanguage(code); err != nil {
			return err
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	current, err := l.Languages(ctx)
	if err != nil {
		return err
	}
	if err := languagesKey.Set(ctx, l.store.settings, languages); err != nil {
		return err
	}
	if current != languages && l.refreshJob != nil {
		l.refreshJob.Request()
	}
	return nil
}
