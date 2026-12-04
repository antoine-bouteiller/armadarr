package movie

import (
	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

var websitePrefixRegex = rx.Replacer{Re: rx.MustCompile(`^(?:(?:\[|\()\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?<!Naruto-Kun\.)(?:[a-z]{2,6}\.[a-z]{2,6}|xn--[a-z0-9-]{4,}|[a-z]{2,})\b(?:\s*(?:\]|\))|[ -]{2,})[ -]*`, regexp2.IgnoreCase)}

var websitePostfixRegex = rx.Replacer{Re: rx.MustCompile(`(?:\[\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?:xn--[a-z0-9-]{4,}|[a-z]{2,6})\b(?:\s*\])$`, regexp2.IgnoreCase)}

var cleanTorrentSuffixRegex = rx.Replacer{Re: rx.MustCompile(`\[(?:ettv|rartv|rarbg|cttv|publichd)\]$`, regexp2.IgnoreCase)}
