package importing

import (
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

const (
	importVideoExtension = ".mp4"
	maxNamingComponent   = 255 // bytes, including the extension
)

// renderName returns the normalized video's MP4 path relative to the existing title folder.
// originalTitle is the optional scene title for this file, not the name of its pack.
// It has no extension. originalFilename is the source basename including its extension.
// renameFormats contains only formats enabled for renaming, in evaluation order.
// This function neither reads settings nor checks occupancy.
func renderName(templates profiles.Naming, match fileMatch, originalTitle, originalFilename string, output ffprobe.Snapshot, renameFormats []string) (string, error) {
	if !validNamingText(originalTitle) || !validNamingText(originalFilename) || strings.ContainsAny(originalFilename, `/\`) {
		return "", fmt.Errorf("invalid original title or source basename")
	}
	var template, slot, seasonFolder string
	values := make(map[string]string)
	var title library.Title
	isAnime := false
	switch kind := match.Parsed.Kind; {
	case match.Movie != nil && match.Series == nil && match.Episode == nil &&
		match.Parsed.Episode == nil && (kind == "" || kind == library.MediaMovie):
		title = match.Movie.Title
		template, slot = templates.Movie, "movie"
		values["movie cleantitle"] = cleanNamingTitle(title.Title, true)
		values["release year"] = namingYear(title.Year)
		if m := match.Parsed.Movie; m != nil {
			values["edition tags"] = namingEdition(m.Edition)
		} else {
			values["edition tags"] = ""
		}
	case match.Movie == nil && match.Series != nil && match.Episode != nil && match.Episode.SeriesID == match.Series.ID &&
		match.Parsed.Movie == nil && (kind == "" || kind == library.MediaSeries):
		show, episode := match.Series, match.Episode
		title = show.Title
		slot = string(show.SeriesType)
		switch show.SeriesType {
		case library.SeriesStandard:
			template = templates.Standard
		case library.SeriesDaily:
			template = templates.Daily
		case library.SeriesAnime:
			template, isAnime = templates.Anime, true
		default:
			return "", fmt.Errorf("unknown naming series type %q", slot)
		}
		if show.SeasonFolder {
			var err error
			seasonFolder, err = renderNameComponent(templates.Season, map[string]string{"season": strconv.Itoa(int(episode.SeasonNumber))}, 0)
			if err != nil {
				return "", fmt.Errorf("season naming: %w", err)
			}
		}
		year := namingYear(title.Year)
		yearTitle := title.Title
		if year != "" && !namingTitleYear.MatchString(yearTitle) {
			yearTitle += " " + year
		}
		values["series cleantitlewithoutyear"] = cleanNamingTitle(namingTitleYear.ReplaceAllString(title.Title, ""), false)
		values["series cleantitleyear"] = cleanNamingTitle(yearTitle, false)
		values["series year"] = year
		values["tvdbid"] = namingID(show.TVDBID)
		values["season"] = strconv.Itoa(int(episode.SeasonNumber))
		values["episode"] = strconv.Itoa(int(episode.Number))
		values["absolute"] = ""
		if episode.AbsoluteNumber != nil {
			values["absolute"] = namingID(*episode.AbsoluteNumber)
		}
		values["air date"] = "Unknown"
		if episode.AiredAt != nil {
			values["air date"] = episode.AiredAt.UTC().Format("2006 01 02")
		}
		values["episode cleantitle"] = cleanNamingTitle(strings.TrimRight(episode.Title, " .?"), false)
	default:
		return "", fmt.Errorf("naming requires one matched movie or episode")
	}

	values["imdbid"] = ""
	if title.IMDbID != nil {
		values["imdbid"] = *title.IMDbID
	}
	values["tmdbid"] = namingID(title.TMDBID)
	quality := match.Parsed.Quality()
	values["quality full"] = quality.Name
	if quality.Version > 1 {
		if isAnime {
			values["quality full"] += " v" + strconv.Itoa(quality.Version)
		} else {
			values["quality full"] += " Proper"
		}
	}
	if quality.Real > 0 {
		values["quality full"] += " REAL"
	}
	values["release group"] = match.Parsed.ReleaseGroup()
	values["custom formats"] = strings.Join(renameFormats, " ")
	values["original title"] = cmp.Or(strings.TrimSpace(originalTitle), strings.TrimSuffix(originalFilename, filepath.Ext(originalFilename)))
	addNamingMediaInfo(values, output)

	stem, err := renderNameComponent(template, values, len(importVideoExtension))
	if err != nil {
		return "", fmt.Errorf("%s naming: %w", slot, err)
	}
	return filepath.Join(seasonFolder, stem+importVideoExtension), nil
}

func namingYear(year *int32) string {
	if year == nil {
		return ""
	}
	return namingID(*year)
}

func namingID(id int32) string {
	if id <= 0 {
		return ""
	}
	return strconv.Itoa(int(id))
}

// A token can have affixes inside its braces, or an enclosing guide tag such as
// {edition-{Edition Tags}}. Only the guide grammar is accepted; literals cannot add directories.
var namingToken = regexp.MustCompile(`(?i)^(\{(?:edition-|imdb-|tmdb-|tvdb-)?)?\{([- ._\[(]*)([a-z0-9]+(?:([- ._])[a-z0-9]+)?)(?::([0-9]+))?([- ._)\]]*)\}(\})?`)

func renderNameComponent(template string, values map[string]string, extensionLen int) (string, error) {
	if strings.TrimSpace(template) == "" {
		return "", fmt.Errorf("selected template unavailable")
	}
	if !validNamingText(template) || strings.ContainsAny(template, `/\<>"|?*`) {
		return "", fmt.Errorf("unsafe template %q", template)
	}
	limit := maxNamingComponent - extensionLen
	titleLimit := limit
	if values["episode cleantitle"] != "" {
		// Like Sonarr, budget for the other tokens before cutting the episode title.
		withoutTitle, err := expandName(template, values, 0)
		if err != nil {
			return "", err
		}
		titleLimit = max(0, limit-len(withoutTitle))
	}
	component, err := expandName(template, values, titleLimit)
	if err != nil {
		return "", err
	}
	component = cleanRenderedName(component)
	if component == "" || component[0] == '.' || len(component) > limit || strings.ContainsRune(component, ':') {
		return "", fmt.Errorf("invalid rendered component %q", component)
	}
	return component, nil
}

func expandName(template string, values map[string]string, titleLimit int) (string, error) {
	var result strings.Builder
	for template != "" {
		i := strings.IndexAny(template, "{}")
		if i < 0 {
			result.WriteString(template)
			break
		}
		result.WriteString(template[:i])
		template = template[i:]
		groups := namingToken.FindStringSubmatch(template)
		if groups == nil || (groups[1] == "") != (groups[7] == "") {
			return "", fmt.Errorf("invalid naming token near %q", template)
		}
		whole, wrapper, prefix, token, sep, format, suffix, closeBrace := groups[0], groups[1], groups[2], groups[3], groups[4], groups[5], groups[6], groups[7]
		template = template[len(whole):]
		key := strings.ToLower(strings.ReplaceAll(token, cmp.Or(sep, " "), " "))
		value, ok := values[key]
		if !ok {
			return "", fmt.Errorf("unsupported naming token %q", token)
		}
		if !validNamingText(value) {
			return "", fmt.Errorf("invalid text for %q", token)
		}
		value = strings.TrimSpace(value)
		switch key {
		case "season", "episode", "absolute":
			if strings.Trim(format, "0") != "" || len(format) > 3 {
				return "", fmt.Errorf("invalid padding for %q", token)
			}
			if value != "" && len(value) < len(format) {
				value = strings.Repeat("0", len(format)-len(value)) + value
			}
		case "episode cleantitle":
			if format != "" {
				length, err := strconv.Atoi(format)
				if err != nil || length < 3 {
					return "", fmt.Errorf("invalid truncation for %q", token)
				}
				length = min(titleLimit, length)
				value = truncateNamingTitle(value, length)
			} else {
				value = truncateNamingTitle(value, titleLimit)
			}
		default:
			if format != "" {
				return "", fmt.Errorf("unsupported format for %q", token)
			}
		}
		switch {
		case token == strings.ToLower(token):
			value = strings.ToLower(value)
		case token == strings.ToUpper(token):
			value = strings.ToUpper(value)
		}
		if sep != "" && sep != " " {
			value = strings.ReplaceAll(value, " ", sep)
		}
		value = strings.TrimLeft(strings.TrimRight(namingIllegalChars.Replace(value), " "), " .")
		if value != "" {
			result.WriteString(wrapper + prefix + value + suffix + closeBrace)
		}
	}
	return result.String(), nil
}

var (
	namingTitleYear         = regexp.MustCompile(`\(\d{4}\)$`)
	namingTitleReplacements = strings.NewReplacer("&", "and", "/", " ")
	namingIllegalChars      = strings.NewReplacer(": ", " - ", ":", "-", `\`, "+", "/", "+", "<", "", ">", "", "?", "!", "*", "-", "|", "", `"`, "")
	namingDevice            = regexp.MustCompile(`(?i)^(?:aux|com[1-9]|con|lpt[1-9]|nul|prn)(\.|$)`)
	namingEditionCaps       = regexp.MustCompile(`(?i)\b(?:imax|3d|sdr|hdr|dv)\b`)
	namingEditionOrd        = regexp.MustCompile(`(?i)\b\d{1,3}(?:st|nd|rd|th)\b`)
)

func validNamingText(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

func cleanRenderedName(name string) string {
	var result strings.Builder
	var last rune
	for _, r := range strings.TrimSpace(name) {
		if r != last || !strings.ContainsRune("- ._", r) {
			result.WriteRune(r)
		}
		last = r
	}
	name = strings.TrimRight(result.String(), "- ._")
	// The truncation marker survives repeated-dot cleanup and trailing separator trimming.
	name = strings.ReplaceAll(name, "\x00", "...")
	if device := namingDevice.FindString(name); device != "" {
		if strings.HasSuffix(device, ".") {
			name = strings.TrimSuffix(device, ".") + "_" + name[len(device):]
		} else {
			name += "_"
		}
	}
	return name
}

func truncateNamingTitle(value string, limit int) string {
	if limit == 0 {
		return ""
	}
	if len(value) <= limit {
		return value
	}
	if limit < 3 {
		return ""
	}
	end := limit - 3
	for !utf8.RuneStart(value[end]) {
		end--
	}
	return strings.TrimRight(value[:end], " .") + "\x00"
}

// These are the clean-title rules in the Radarr/Sonarr filename builders, not the
// parser's much more aggressive rules for comparing release and catalog titles.
func cleanNamingTitle(title string, movie bool) string {
	if !validNamingText(title) {
		return title
	}
	title = namingTitleReplacements.Replace(title)
	var result strings.Builder
	var previous rune
	for i, char := range title {
		rest := title[i+utf8.RuneLen(char):]
		next, _ := utf8.DecodeRuneInString(rest)
		remove := strings.ContainsRune("()[]{}", char) ||
			(unicode.IsSpace(previous) && unicode.IsSpace(next) && strings.ContainsRune(",<>\\;:'\"|`’~!?@$%^*-_=", char)) ||
			(strings.ContainsRune("'`’:?,", char) && (rest == "" || unicode.IsSpace(next) || namingContraction(rest)))
		if !remove {
			result.WriteRune(char)
		}
		previous = char
	}
	clean := result.String()
	if movie {
		clean = strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Mn, r) {
				return -1
			}
			return r
		}, norm.NFD.String(clean))
	}
	return clean
}

func namingContraction(rest string) bool {
	for end := 1; end <= 2 && end < len(rest); end++ {
		if next, _ := utf8.DecodeRuneInString(rest[end:]); unicode.IsSpace(next) {
			switch strings.ToLower(rest[:end]) {
			case "s", "m", "t", "ve", "ll", "d", "re":
				return true
			}
		}
	}
	return false
}

func namingEdition(edition string) string {
	if !validNamingText(edition) {
		return edition
	}
	parts := strings.Split(edition, "_")
	titleCase := cases.Title(language.English)
	for i, part := range parts {
		part = namingEditionOrd.ReplaceAllStringFunc(titleCase.String(part), strings.ToLower)
		parts[i] = namingEditionCaps.ReplaceAllStringFunc(part, strings.ToUpper)
	}
	return strings.Join(parts, "_")
}
