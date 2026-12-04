package movie

import (
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

func parseReleaseGroup(session *rx.Session, title string) string {
	title = removeFileExtension(session, strings.TrimSpace(title))
	title = websitePrefixRegex.Replace(session, title)
	title = cleanTorrentSuffixRegex.Replace(session, title)

	if m := session.Match(animeReleaseGroupRegex, title); m != nil {
		return rx.Group(m, "subgroup")
	}
	title = cleanReleaseGroupRegex.Replace(session, title)
	if m := lastMatch(session.Matches(exceptionReleaseGroupRegexExact, title)); m != nil {
		return rx.Group(m, "releasegroup")
	}
	if m := lastMatch(session.Matches(exceptionReleaseGroupRegex, title)); m != nil {
		return rx.Group(m, "releasegroup")
	}
	if m := lastMatch(session.Matches(releaseGroupRegex, title)); m != nil {
		group := rx.Group(m, "releasegroup")
		if _, ok := parseInt(group); !ok && !session.IsMatch(invalidReleaseGroupRegex, group) {
			return group
		}
	}
	return ""
}
