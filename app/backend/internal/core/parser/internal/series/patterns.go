package series

import (
	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

var specialEpisodeTitleRegex = []*regexp2.Regexp{
	rx.MustCompile(`\.S\d+E00\.(?<episodetitle>.+?)(?:\.(?:720p|1080p|2160p|HDTV|WEB|WEBRip|WEB-DL)\.|$)`, regexp2.IgnoreCase),
	rx.MustCompile(`\.S\d+\.Special\.(?<episodetitle>.+?)(?:\.(?:720p|1080p|2160p|HDTV|WEB|WEBRip|WEB-DL)\.|$)`, regexp2.IgnoreCase),
}

var rejectHashedReleasesRegexes = []*regexp2.Regexp{
	rx.MustCompile(`^[0-9a-zA-Z]{32}`, 0),
	rx.MustCompile(`^[a-z0-9]{24}$`, 0),
	rx.MustCompile(`^[A-Z]{11}\d{3}$`, 0),
	rx.MustCompile(`^[a-z]{12}\d{3}$`, 0),
	rx.MustCompile(`^Backup_\d{5,}S\d{2}-\d{2}$`, 0),
	rx.MustCompile(`^123$`, 0),
	rx.MustCompile(`^abc$`, regexp2.IgnoreCase),
	rx.MustCompile(`^abc[-_. ]xyz`, regexp2.IgnoreCase),
	rx.MustCompile(`^b00bs$`, regexp2.IgnoreCase),
	rx.MustCompile(`^\d{6}_\d{2}$`, 0),
	rx.MustCompile(`^[0-9a-zA-Z]{30}`, 0),
	rx.MustCompile(`^[0-9a-zA-Z]{26}`, 0),
	rx.MustCompile(`^[0-9a-zA-Z]{39}`, 0),
	rx.MustCompile(`^[0-9a-zA-Z]{24}`, 0),
}

var seasonFolderRegexes = []*regexp2.Regexp{
	rx.MustCompile(`^(Season[ ._-]*\d+|Specials)$`, 0),
}

var preSubstitutionRegex = []rx.Replacer{
	{Re: rx.MustCompile(`\.E(\d{2,4})\.\d{6}\.(.*-(F1RST|NEXT))$`, 0), With: ".S01E$1.$2"},
	{Re: rx.MustCompile(`^\[(?:(?<subgroup>[^\]]+?)(?:[\u4E00-\u9FCC]+)?)\]\[(?<title>[^\]]+?)(?:\s(?<chinesetitle>[\u4E00-\u9FCC][^\]]*?))\]\[(?:(?:[\u4E00-\u9FCC]+?)?(?<episode>\d{1,4})(?:[\u4E00-\u9FCC]+?)?)\]`, 0), With: "[${subgroup}] ${title} - ${episode} - "},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]*?(?:LoliHouse|ZERO|Lilith-Raws|Skymoon-Raws|orion origin)[^\]]*?)\](?<title>[^\[\]]+?)(?: - (?<episode>[0-9-]+)\s*|\[第?(?<episode>[0-9]+(?:-[0-9]+)?)话?(?:END|完)?\])\[`, 0), With: "[${subgroup}][${title}][${episode}]["},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\[\]]+?)(?:\s(?:S?(?<!\d+)((0)(?<season>\d)|(?<season>[1-9]\d))(?!\d+)))\]?(?:\[\d{4}\])?\[第?(?<episode>[0-9]+(?:-[0-9]+)?)(?:话|集)?(?: ?END|完| ?Fin)?\]`, 0), With: "[${subgroup}] ${title} S${season} - ${episode} "},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]+)\]\[(?<chinesetitle>(?<![^a-zA-Z0-9])[^a-zA-Z0-9]+)(?<title>[^\]]+?)\](?:\[\d{4}\])?\[第?(?<episode>[0-9]+(?:-[0-9]+)?)(?:话|集)?(?: ?END|完| ?Fin)?\]`, 0), With: "[${subgroup}] ${title} - ${episode} "},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\]]+?)\]?(?:\[\d{4}\])?\[(?:第|全)?(?<episode>[0-9]{1,4}-[0-9]{1,4})(?:话|集)?\](?:\[(?<language>.+?)\+.+?\])[_. ](?<title>.+?)S(?<season>[0-9]{1,2})(?<rest>.+?)$`, 0), With: "${title}S${season}E${episode}.${language}${rest}"},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\]]+?)\]?(?:\[\d{4}\])?\[(?:全)?(?<episode>[0-9]{1,4})(?:话|集)?\](?:\[(?<language>.+?)\+.+?\])[_. ](?<title>.+?)S(?<season>[0-9]{1,2})(?<rest>.+?)$`, 0), With: "${title}S${season}.${language}${rest}"},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\]]+?)\]?(?:\[\d{4}\])?\[第?(?<episode>[0-9]{1,4}(?:-[0-9]{1,4})?)(?:话|集)?(?: ?END|完| ?Fin)?\]`, 0), With: "[${subgroup}] ${title} - ${episode} "},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\s/\s))(?<title>[^\[\]]+?)(?:\s(?:S?(?<!\d+)((0)(?<season>\d)|(?<season>[1-9]\d))(?!\d+)))(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?)话?(?:END|完)?`, 0), With: "[${subgroup}] ${title} S${season} - ${episode} "},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<title>[^\]]+?)(?:\s/\s))(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?(?![a-z]))话?(?:END|完)?`, 0), With: "[${subgroup}] ${title} - ${episode} "},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\s/\s))(?<title>[^\]]+?)(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?(?![a-z]))话?(?:END|完)?`, 0), With: "[${subgroup}] ${title} - ${episode} "},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]+)\](?:(?<chinesubgroup>\[(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*\])+)\[(?<title>[^\]]+?)\](?<junk>\[[^\]]+\])*\[(?<episode>[0-9]+(?:-[0-9]+)?)( END| Fin)?\]`, 0), With: "[${subgroup}] ${title} - ${episode} "},
	{Re: rx.MustCompile(`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\s\|\s))(?<title>[^\]]+?)(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?(?![a-z]))话?(?:END|完)?`, 0), With: "[${subgroup}] ${title} - ${episode} "},
	{Re: rx.MustCompile(`^(?<title>.+?(?=[ ._-]\()).+?\((?<year>\d{4})\/(?<info>S[^\/]+)`, 0), With: "${title} (${year}) - ${info} "},
}

var pathPreSubstitutionRegex = []rx.Replacer{
	{Re: rx.MustCompile(`(?<separator>^|[-_. ])S(?<season>(?<!\d+)\d{1,2}(?!\d+)) (?<episode>(?<!\d+)\d{1,2}(?!\d+))(?!\d+)`, regexp2.IgnoreCase), With: "${separator}S${season}E${episode}"},
}
var reversedTitleRegex = rx.MustCompile(`(?:^|[-._ ])(p027|p0801|\d{2,3}E-?\d{2}S)[-._ ]`, 0)

var animeSeasonReleaseMetadataRegex = rx.MustCompile(`\[[^\[\]]+\]|\([^()]+\)|\{[^{}]+\}`, 0)

var animeSpecialMarkerRegex = rx.MustCompile(`\b(special|ova|ovd|ncop|nced)\b`, regexp2.IgnoreCase)

var normalizeRegex = rx.Replacer{Re: rx.MustCompile(`((?:\b|_)(?<!^)([aà](?!$)|an|the|and|or|of)(?!$)(?:\b|_))|\W|_`, regexp2.IgnoreCase), With: ""}

var percentRegex = rx.MustCompile(`(?<=\b\d+)%`, 0)

var simpleTitleRegex = rx.Replacer{Re: rx.MustCompile(`(?:(480|540|576|720|1080|1440|2160)[ip]|(?<![a-z0-9])[248]k(?![a-z0-9])|[xh][\W_]?26[456]|DD\W?5\W1|[<>?*]|848x480|1280x720|1920x1080|3840x2160|4096x2160|(?<![a-f0-9])(8|10)[ -]?(b(?![a-z0-9])|bit))\s*?`, regexp2.IgnoreCase), With: ""}

var sixDigitAirDateRegex = rx.MustCompile(`(?<=[_.-])(?<airdate>(?<!\d)(?<airyear>[1-9]\d{1})(?<airmonth>[0-1][0-9])(?<airday>[0-3][0-9]))(?=[_.-])`, regexp2.IgnoreCase)

var cleanQualityBracketsRegex = rx.MustCompile(`\[[a-z0-9 ._-]+\]$`, regexp2.IgnoreCase)

var yearInTitleRegex = rx.MustCompile(`^(?<title>.+?)[-_. ]+?[\(\[]?(?<year>\d{4})[\]\)]?`, regexp2.IgnoreCase)

var titleComponentsRegex = rx.MustCompile(`^(?:(?<title>.+?) \((?<title>.+?)\)|(?<title>.+?) \| (?<title>.+?)|(?<title>.+?) AKA (?<title>.+?)|(?<title>.+?) / (?<title>.+?))$`, regexp2.IgnoreCase)

var partRegex = rx.MustCompile(`\(\d+\)$`, 0)

var punctuationRegex = rx.MustCompile(`[^\w\s]`, 0)

var articleWordRegex = rx.MustCompile(`^(a|an|the)\s`, regexp2.IgnoreCase)

var duplicateSpacesRegex = rx.MustCompile(`\s{2,}`, 0)

var seasonFolderRegex = rx.MustCompile(`^(?:S|Season|Saison|Series|Stagione|Sezon)[-_. ]*(?<season>(?<!\d+)\d{1,4}(?!\d+))(?:[_. ]+(?!\d+)|$)`, regexp2.IgnoreCase)

var simpleEpisodeNumberRegex = rx.MustCompile(`^[ex]?(?<episode>(?<!\d+)\d{1,3}(?!\d+))(?:[ex-](?<episode>(?<!\d+)\d{1,3}(?!\d+)))?(?:[_. ](?!\d+)(?<remaining>.+)|$)`, regexp2.IgnoreCase)

var requestInfoRegex = rx.MustCompile(`^(?:\[.+?\])+`, 0)

var websitePrefixRegex = rx.Replacer{Re: rx.MustCompile(`^(?:(?:\[|\()\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?<!Naruto-Kun\.)(?:[a-z]{2,6}\.[a-z]{2,6}|xn--[a-z0-9-]{4,}|[a-z]{2,})\b(?:\s*(?:\]|\))|[ -]{2,})[ -]*`, regexp2.IgnoreCase), With: ""}

var websitePostfixRegex = rx.Replacer{Re: rx.MustCompile(`(?:\[\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?:xn--[a-z0-9-]{4,}|[a-z]{2,6})\b(?:\s*\])$`, regexp2.IgnoreCase), With: ""}

var cleanTorrentSuffixRegex = rx.Replacer{Re: rx.MustCompile(`\[(?:ettv|rartv|rarbg|cttv|publichd)\]$`, regexp2.IgnoreCase), With: ""}
