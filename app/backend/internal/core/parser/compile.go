// Package parser parses movie and episode release names as Radarr and Sonarr do, and maps a parsed
// episode name to catalog episodes.
package parser

import (
	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

// MatchTimeout bounds one match, and ParseBudget the matches of one parse.
const (
	MatchTimeout = rx.MatchTimeout
	ParseBudget  = rx.ParseBudget
)

// Compile compiles a .NET pattern with opts and MatchTimeout.
func Compile(pattern string, opts regexp2.RegexOptions) (*regexp2.Regexp, error) {
	return rx.Compile(pattern, opts)
}
