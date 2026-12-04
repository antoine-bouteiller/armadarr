package series

import (
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

func parseReleaseGroup(s *rx.Session, title string) string {
	title = removeFileExtension(s, strings.TrimSpace(title))
	for _, replace := range preSubstitutionRegex {
		if replace.TryReplace(s, &title) {
			break
		}
	}
	title = websitePrefixRegex.Replace(s, title)
	title = cleanTorrentSuffixRegex.Replace(s, title)
	if m := s.Match(animeReleaseGroupRegex, title); m != nil {
		return rx.Group(m, "subgroup")
	}
	title = cleanReleaseGroupRegex.Replace(s, title)
	if m := lastMatch(s.Matches(exceptionReleaseGroupRegex, title)); m != nil {
		return rx.Group(m, "releasegroup")
	}
	if m := lastMatch(s.Matches(exceptionReleaseGroupRegexExact, title)); m != nil {
		return rx.Group(m, "releasegroup")
	}
	if m := lastMatch(s.Matches(releaseGroupRegex, title)); m != nil {
		group := rx.Group(m, "releasegroup")
		if _, ok := parseInt(group); !ok && !s.IsMatch(invalidReleaseGroupRegex, group) {
			return group
		}
	}
	return ""
}
