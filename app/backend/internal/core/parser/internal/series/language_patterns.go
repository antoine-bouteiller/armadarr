package series

import (
	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

const languagesOnlyPattern = `(?<english>\b(?:ing|eng)\b)|(?<italian>\b(?:ita|italian)\b)|(?<german>(?:swiss)?german\b|videomann|ger[. ]dub|\bger\b)|(?<flemish>flemish)|(?<greek>greek)|(?<french>(?:_|\b)(?:FR|VF|VF2|VFF|VFI|VFQ|TRUEFRENCH|FRENCH|FRE|FRA)(?:_|\b))|(?<russian>\b(?:rus|ru)\b)|(?<hungarian>\b(?:HUNDUB|HUN)\b)|(?<hebrew>\bHebDub\b)|(?<polish>\b(?:PL\W?DUB|DUB\W?PL|LEK\W?PL|PL\W?LEK)\b)|(?<chinese>\[(?:CH[ST]|BIG5|GB)\]|简|繁|字幕|国语音轨[.+])|(?<bulgarian>\bbgaudio\b)|(?<spanish>\b(?:español|castellano|esp|spa(?!\(Latino\)))\b)|(?<ukrainian>\b(?:\dx?)?(?:ukr))|(?<thai>\b(?:THAI)\b)|(?<romanian>\b(?:RoDubbed|ROMANIAN)\b)|(?<catalan>[-,. ]cat[. ](?:DD|subs)|\b(?:catalan|catalán)\b)|(?<latvian>\b(?:lat|lav|lv)\b)|(?<turkish>\b(?:tur)\b)|(?<urdu>\burdu\b)|(?<romansh>\b(?:romansh|rumantsch|romansch)\b)|(?<georgian>\b(?:geo|ka|kat|georgian)\b)|(?<irish>\b(?:irish|gaeilge)\b)|(?<japanese>\(JA\)|JAP|JPN)|(?<portuguese>[_. ]por[_. ])|(?<original>\b(?:orig|original)\b)`

var languageRegex = rx.MustCompile(`(?:`+languagesOnlyPattern+`)(?!(?:[-_. ](?:`+languagesOnlyPattern+`))*[-_. ]subs?)`, regexp2.IgnoreCase)

var caseSensitiveLanguageRegex = rx.MustCompile(`(?:(?i)(?<!SUB[\W|_|^]))(?:(?<lithuanian>\bLT\b)|(?<czech>\bCZ\b)|(?<polish>\bPL\b)|(?<bulgarian>\bBG\b)|(?<slovak>\bSK\b)|(?<german>\bDE\b))(?:(?i)(?![\W|_|^]SUB))`, 0)

var germanDualLanguageRegex = rx.MustCompile(`(?<!WEB[-_. ]?)\bDL\b`, regexp2.IgnoreCase)

var germanMultiLanguageRegex = rx.MustCompile(`\bML\b`, regexp2.IgnoreCase)

var subtitleLanguageRegex = rx.MustCompile(`.+?([-_. ](?<tags>forced|foreign|default|cc|psdh|sdh))*[-_. ](?<iso_code>[a-z]{2,3})([-_. ](?<tags>forced|foreign|default|cc|psdh|sdh))*$`, regexp2.IgnoreCase)

var subtitleLanguageTitleRegex = rx.MustCompile(`.+?(\.((?<tags1>forced|foreign|default|cc|psdh|sdh)|(?<iso_code>[a-z]{2,3})))*[-_. ](?<title>[^.]*)(\.((?<tags2>forced|foreign|default|cc|psdh|sdh)|(?<iso_code>[a-z]{2,3})))*$`, regexp2.IgnoreCase)

var (
	subtitleTitleRegex      = rx.MustCompile(`^((?<title>.+) - )?(?<copy>(?<!\d+)\d{1,3}(?!\d+))$`, 0)
	cleanLanguageTitleRegex = []rx.Replacer{
		{Re: rx.MustCompile(`.*?[_. ](S\d{2}(?:E\d{2,4})*[_. ].*)`, regexp2.IgnoreCase), With: "$1"},
	}
)
