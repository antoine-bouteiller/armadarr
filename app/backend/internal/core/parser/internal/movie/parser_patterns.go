package movie

import (
	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

const editionPattern = `\(?\b(?<edition>(((Recut.|Extended.|Ultimate.)?(Director.?s|Collector.?s|Theatrical|Ultimate|Extended|Despecialized|(Special|Rouge|Final|Assembly|Imperial|Diamond|Signature|Hunter|Rekall)(?=(.(Cut|Edition|Version)))|\d{2,3}(th)?.Anniversary)(?:.(Cut|Edition|Version))?(.(Extended|Uncensored|Remastered|Unrated|Uncut|Open.?Matte|IMAX|Fan.?Edit))?|((Uncensored|Remastered|Unrated|Uncut|Open?.Matte|IMAX|Fan.?Edit|Restored|((2|3|4)in1))))))\b\)?`

var reportEditionRegex = rx.MustCompile(`^.+?`+editionPattern, regexp2.IgnoreCase)

var hardcodedSubsRegex = rx.MustCompile(`\b((?<hcsub>(\w+(?<!SOFT|MULTI|HORRIBLE)SUBS?))|(?<hc>(HC|SUBBED)))\b`, regexp2.IgnoreCase|regexp2.IgnorePatternWhitespace)

var reportMovieTitleRegex = []*regexp2.Regexp{
	rx.MustCompile(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)\s*\((?<year>(1(8|9)|20)\d{2})\).*?(?<hash>\[\w{8}\])?(?:$|\.)`, regexp2.IgnoreCase),
	rx.MustCompile(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)\[!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|x|\d+|\]|\W\d+)))+.*?(?<hash>\[\w{8}\])?(?:$|\.)`, regexp2.IgnoreCase),
	rx.MustCompile(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)((v)(?:\d{1,2})(?:([-_. ])))(\[.*)?(?:[\[(][^])])?.*?(?<hash>\[\w{8}\])(?:$|\.)`, regexp2.IgnoreCase),
	rx.MustCompile(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)(\[.*).*?(?<hash>\[\w{8}\])(?:$|\.)`, regexp2.IgnoreCase),
	rx.MustCompile(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+)(?:[\[(][^])]).*?(?<hash>\[\w{8}\])(?:$|\.)`, regexp2.IgnoreCase),
	rx.MustCompile(`^(?<title>(?![(\[]).+?)((\W|_))(`+editionPattern+`.{1,3})?(?:(?<!(19|20)\d{2}.*?)(?<!(?:Good|The)[_ .-])(German|TrueFrench))(.+?)(?=((19|20)\d{2}|$))(?<year>(19|20)\d{2}(?!p|i|\d+|\]|\W\d+))?(\W+|_|$)(?!\\)`, regexp2.IgnoreCase),
	rx.MustCompile(`^(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)\[!]))*`+editionPattern+`.{1,3}(?<year>(1(8|9)|20)\d{2}(?!p|i|\d+|\]|\W\d+)))+(\W+|_|$)(?!\\)`, regexp2.IgnoreCase),
	rx.MustCompile(`^(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)\[!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|(1(8|9)|20)\d{2}|\]|\W+(1(8|9)|20)\d{2})))+(\W+|_|$)(?!\\)`, regexp2.IgnoreCase),
	rx.MustCompile(`^(?<title>.+?)?(?:(?:[-_\W](?<![()\[!]))*(?<year>(\[\w *\])))+(\W+|_|$)(?!\\)`, regexp2.IgnoreCase),
	rx.MustCompile(`^(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|\d+|\W\d+)))+(\W+|_|$)(?!\\)`, regexp2.IgnoreCase),
	rx.MustCompile(`^(?<title>.+?)?(?:(?:[-_\W](?<![)\[!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|\d+|\]|\W\d+)))+(\W+|_|$)(?!\\)`, regexp2.IgnoreCase),
}

var reportMovieTitleFolderRegex = []*regexp2.Regexp{
	rx.MustCompile(`^(?:(?:[-_\W](?<![)!]))*(?<year>(19|20)\d{2}(?!p|i|\d+|\W\d+)))+(\W+|_|$)(?<title>.+?)?$`, 0),
}

var rejectHashedReleasesRegex = []*regexp2.Regexp{
	rx.MustCompile(`^[0-9a-zA-Z]{32}`, 0),
	rx.MustCompile(`^[a-z0-9]{24}$`, 0),
	rx.MustCompile(`^[A-Z]{11}\d{3}$`, 0),
	rx.MustCompile(`^[a-z]{12}\d{3}$`, 0),
	rx.MustCompile(`^Backup_\d{5,}S\d{2}-\d{2}$`, 0),
	rx.MustCompile(`^123$`, 0),
	rx.MustCompile(`^abc$`, regexp2.IgnoreCase),
	rx.MustCompile(`^abc[-_. ]xyz`, regexp2.IgnoreCase),
	rx.MustCompile(`^b00bs$`, regexp2.IgnoreCase),
}

var reversedTitleRegex = rx.MustCompile(`(?:^|[-._ ])(p027|p0801)[-._ ]`, 0)

var alternativeTitleRegex = rx.MustCompile(`[ ]+(?:AKA|\/)[ ]+`, regexp2.IgnoreCase)

var bracketedAlternativeTitleRegex = rx.MustCompile(`(.*) \([ ]*AKA[ ]+(.*)\)`, regexp2.IgnoreCase)

var normalizeAlternativeTitleRegex = rx.MustCompile(`[ ]+(?:A\.K\.A\.)[ ]+`, regexp2.IgnoreCase)

var normalizeRegex = rx.MustCompile(`((?:\b|_)(?<!^|[^a-zA-Z0-9_']\w[^a-zA-Z0-9_'])([aà](?!$|[^a-zA-Z0-9_']\w[^a-zA-Z0-9_'])|an|the|and|or|of)(?!$)(?:\b|_))|\W|_`, regexp2.IgnoreCase)

var reportImdbID = rx.MustCompile(`(?<imdbid>tt\d{7,8})`, regexp2.IgnoreCase)

var reportTmdbID = rx.MustCompile(`tmdb(id)?-(?<tmdbid>\d+)`, regexp2.IgnoreCase)

var simpleTitleRegex = rx.Replacer{Re: rx.MustCompile(`(?:(480|540|576|720|1080|2160)[ip]|[xh][\W_]?26[45]|DD\W?5\W1|[<>?*]|848x480|1280x720|1920x1080|3840x2160|4096x2160|(8|10)b(it)?|10-bit)\s*?(?![a-b0-9])`, regexp2.IgnoreCase)}

var simpleReleaseTitleRegex = rx.MustCompile(`\s*(?:[<>?*|])`, regexp2.IgnoreCase)

var cleanQualityBracketsRegex = rx.MustCompile(`\[[a-z0-9 ._-]+\]$`, regexp2.IgnoreCase)

var specialCharRegex = rx.MustCompile(`(\&|\:|\\|\/)+`, 0)

var punctuationRegex = rx.MustCompile(`[^\w\s]`, 0)

var articleWordRegex = rx.MustCompile(`^(a|an|the)\s`, regexp2.IgnoreCase)

var duplicateSpacesRegex = rx.MustCompile(`\s{2,}`, 0)

var requestInfoRegex = rx.MustCompile(`^(?:\[.+?\])+`, 0)
