// Package rx compiles the parser's .NET patterns and runs every match of one parse under its time
// limits.
package rx

import (
	"errors"
	"slices"
	"strconv"
	"strings"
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
	// TimedOut lists, once each, the source of every pattern whose match failed, then Budget once
	// the budget is spent. A failure is a timeout or regexp2's backtracking stack limit: both mean
	// the input drove the pattern pathological.
	TimedOut []string
}

// NewSession starts a parse, and its budget.
func NewSession() *Session {
	return &Session{deadline: time.Now().Add(ParseBudget)}
}

// regexp2 reads deadlines from a clock goroutine that falls behind when every CPU is busy, so a
// match can report a timeout microseconds after it starts. Such a match is run again.
const earlyTimeoutRetries = 3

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

// run runs one match under the budget, and reports whether it completed.
func (s *Session) run(pattern *regexp2.Regexp, match func() error) bool {
	for attempt := 0; ; attempt++ {
		if !s.allow() {
			return false
		}
		start := time.Now()
		err := match()
		if err == nil {
			return true
		}
		if errors.Is(err, regexp2.ErrMatchTimeout) && time.Since(start) < MatchTimeout && attempt < earlyTimeoutRetries {
			continue
		}
		if !slices.Contains(s.TimedOut, pattern.String()) {
			s.TimedOut = append(s.TimedOut, pattern.String())
		}
		return false
	}
}

// Match returns the first match of re in input, or nil.
func (s *Session) Match(re *regexp2.Regexp, input string) *regexp2.Match {
	var m *regexp2.Match
	if !s.run(re, func() (err error) { m, err = re.FindStringMatch(input); return err }) {
		return nil
	}
	return m
}

// IsMatch reports whether re matches input.
func (s *Session) IsMatch(re *regexp2.Regexp, input string) bool {
	var ok bool
	return s.run(re, func() (err error) { ok, err = re.MatchString(input); return err }) && ok
}

// Matches returns every match of re in input, or nil when any of them fails. The budget is checked
// before each match, since a long input can hold many.
func (s *Session) Matches(pattern *regexp2.Regexp, input string) []*regexp2.Match {
	m := s.Match(pattern, input)
	var all []*regexp2.Match
	for m != nil {
		all = append(all, m)
		prev := m
		if !s.run(pattern, func() (err error) { m, err = pattern.FindNextMatch(prev); return err }) {
			return nil
		}
	}
	return all
}

// Replace replaces every match of re in input with the .NET replacement pattern repl. It returns
// input unchanged when a match fails.
func (s *Session) Replace(re *regexp2.Regexp, input, repl string) string {
	return s.ReplaceFunc(re, input, func(m regexp2.Match) string { return expand(&m, repl) })
}

// ReplaceFunc is Replace with a function computing each replacement.
func (s *Session) ReplaceFunc(re *regexp2.Regexp, input string, eval regexp2.MatchEvaluator) string {
	matches := s.Matches(re, input)
	if len(matches) == 0 {
		return input
	}
	runes := []rune(input)
	var builder strings.Builder
	prev := 0
	for _, m := range matches {
		builder.WriteString(string(runes[prev:m.RuneIndex]))
		builder.WriteString(eval(*m))
		prev = m.RuneIndex + m.RuneLength
	}
	builder.WriteString(string(runes[prev:]))
	return builder.String()
}

// expand substitutes the .NET replacement tokens the ported patterns use: $$, $&, $N and ${name}.
// A token naming no group stays literal, as in .NET.
func expand(match *regexp2.Match, repl string) string {
	if !strings.Contains(repl, "$") {
		return repl
	}
	var builder strings.Builder
	for i := 0; i < len(repl); i++ {
		if repl[i] != '$' || i+1 == len(repl) {
			builder.WriteByte(repl[i])
			continue
		}
		rest := repl[i+1:]
		switch {
		case rest[0] == '$':
			builder.WriteByte('$')
			i++
		case rest[0] == '&':
			builder.WriteString(match.String())
			i++
		case rest[0] == '{':
			end := strings.IndexByte(rest, '}')
			if end < 0 {
				builder.WriteByte('$')
				continue
			}
			group := match.GroupByName(rest[1:end])
			if group == nil {
				if n, err := strconv.Atoi(rest[1:end]); err == nil {
					group = match.GroupByNumber(n)
				}
			}
			if group == nil {
				builder.WriteByte('$')
				continue
			}
			builder.WriteString(groupValue(group))
			i += end + 1
		case rest[0] >= '0' && rest[0] <= '9':
			digits := len(rest) - len(strings.TrimLeft(rest, "0123456789"))
			n, err := strconv.Atoi(rest[:digits])
			group := (*regexp2.Group)(nil)
			if err == nil {
				group = match.GroupByNumber(n)
			}
			if group == nil {
				builder.WriteByte('$')
				continue
			}
			builder.WriteString(groupValue(group))
			i += digits
		default:
			builder.WriteByte('$')
		}
	}
	return builder.String()
}

func groupValue(g *regexp2.Group) string {
	if len(g.Captures) == 0 {
		return ""
	}
	return g.String()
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
	group := m.GroupByName(name)
	if group == nil {
		return nil
	}
	out := make([]string, len(group.Captures))
	for i := range group.Captures {
		out[i] = group.Captures[i].String()
	}
	return out
}
