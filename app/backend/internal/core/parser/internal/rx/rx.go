// Package rx compiles the parser's .NET patterns and runs every match of one parse under its time
// limits.
package rx

import (
	"time"

	"github.com/dlclark/regexp2/v2"
)

// MatchTimeout bounds one match, and ParseBudget the matches of one parse.
const (
	MatchTimeout = 10 * time.Millisecond
	ParseBudget  = 250 * time.Millisecond
	// The default 100 ms period would stretch a 10 ms limit to up to 200 ms.
	checkPeriod = 5 * time.Millisecond
)

// Budget is the TimedOut entry of a parse that spent ParseBudget.
const Budget = "budget"

func init() {
	regexp2.SetTimeoutCheckPeriod(checkPeriod)
}

// Compile compiles a .NET pattern with opts and MatchTimeout.
func Compile(pattern string, opts regexp2.RegexOptions) (*regexp2.Regexp, error) {
	re, err := regexp2.Compile(pattern, opts)
	if err != nil {
		return nil, err
	}
	re.MatchTimeout = MatchTimeout
	return re, nil
}

// MustCompile is Compile for package-level patterns.
func MustCompile(pattern string, opts regexp2.RegexOptions) *regexp2.Regexp {
	re, err := Compile(pattern, opts)
	if err != nil {
		panic(err)
	}
	return re
}

// Session runs the matches of one parse. A match that fails counts as no match, and once
// ParseBudget is spent no further match runs. It is not safe for concurrent use.
type Session struct {
	deadline time.Time
	spent    bool
	// TimedOut lists the source of every pattern whose match failed, then Budget once the budget
	// is spent. A failure is a timeout or regexp2's backtracking stack limit: both mean the input
	// drove the pattern pathological.
	TimedOut []string
}

// NewSession starts a parse, and its budget.
func NewSession() *Session {
	return &Session{deadline: time.Now().Add(ParseBudget)}
}

func (s *Session) allow() bool {
	if s.spent {
		return false
	}
	if !time.Now().Before(s.deadline) {
		s.spent = true
		s.TimedOut = append(s.TimedOut, Budget)
		return false
	}
	return true
}

func (s *Session) fail(re *regexp2.Regexp) {
	s.TimedOut = append(s.TimedOut, re.String())
}

// Match returns the first match of re in input, or nil.
func (s *Session) Match(re *regexp2.Regexp, input string) *regexp2.Match {
	if !s.allow() {
		return nil
	}
	m, err := re.FindStringMatch(input)
	if err != nil {
		s.fail(re)
		return nil
	}
	return m
}

// IsMatch reports whether re matches input.
func (s *Session) IsMatch(re *regexp2.Regexp, input string) bool {
	if !s.allow() {
		return false
	}
	ok, err := re.MatchString(input)
	if err != nil {
		s.fail(re)
		return false
	}
	return ok
}

// Matches returns every match of re in input, or nil when any of them fails.
func (s *Session) Matches(re *regexp2.Regexp, input string) []*regexp2.Match {
	if !s.allow() {
		return nil
	}
	var all []*regexp2.Match
	m, err := re.FindStringMatch(input)
	for ; m != nil && err == nil; m, err = re.FindNextMatch(m) {
		all = append(all, m)
	}
	if err != nil {
		s.fail(re)
		return nil
	}
	return all
}

// Replace replaces every match of re in input with the .NET replacement pattern repl. It returns
// input unchanged when the match fails.
func (s *Session) Replace(re *regexp2.Regexp, input, repl string) string {
	if !s.allow() {
		return input
	}
	out, err := re.Replace(input, repl, -1, -1)
	if err != nil {
		s.fail(re)
		return input
	}
	return out
}

// ReplaceFunc is Replace with a function computing each replacement.
func (s *Session) ReplaceFunc(re *regexp2.Regexp, input string, eval regexp2.MatchEvaluator) string {
	if !s.allow() {
		return input
	}
	out, err := re.ReplaceFunc(input, eval, -1, -1)
	if err != nil {
		s.fail(re)
		return input
	}
	return out
}

// Replacer is a pattern with its replacement, as Sonarr's and Radarr's RegexReplace.
type Replacer struct {
	Re   *regexp2.Regexp
	With string
	Func regexp2.MatchEvaluator // used instead of With when set
}

// Replace replaces every match in input.
func (r Replacer) Replace(s *Session, input string) string {
	if r.Func != nil {
		return s.ReplaceFunc(r.Re, input, r.Func)
	}
	return s.Replace(r.Re, input, r.With)
}

// TryReplace replaces in *input and reports whether the pattern matched.
func (r Replacer) TryReplace(s *Session, input *string) bool {
	matched := s.IsMatch(r.Re, *input)
	*input = r.Replace(s, *input)
	return matched
}

// Group returns the last capture of the named group, or "" when it did not participate.
func Group(m *regexp2.Match, name string) string {
	g := m.GroupByName(name)
	if g == nil || len(g.Captures) == 0 {
		return ""
	}
	return g.String()
}

// Success reports whether the named group participated in m, as .NET's Group.Success.
func Success(m *regexp2.Match, name string) bool {
	g := m.GroupByName(name)
	return g != nil && len(g.Captures) > 0
}

// Captures returns every capture of the named group, in order.
func Captures(m *regexp2.Match, name string) []string {
	g := m.GroupByName(name)
	if g == nil {
		return nil
	}
	out := make([]string, len(g.Captures))
	for i := range g.Captures {
		out[i] = g.Captures[i].String()
	}
	return out
}
