package rx

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dlclark/regexp2/v2"
)

var catastrophic = MustCompile(`^(a+)+$`, regexp2.None)

func pathological() string { return strings.Repeat("a", 40) + "b" }

func TestCompileSetsMatchTimeout(t *testing.T) {
	pattern, err := Compile(`a`, regexp2.IgnoreCase)
	if err != nil {
		t.Fatal(err)
	}
	if pattern.MatchTimeout != MatchTimeout {
		t.Fatalf("MatchTimeout = %v, want %v", pattern.MatchTimeout, MatchTimeout)
	}
	if ok, _ := pattern.MatchString("A"); !ok {
		t.Fatal("IgnoreCase not applied")
	}
}

func TestCompileRejectsInvalidPattern(t *testing.T) {
	if _, err := Compile(`(`, regexp2.None); err == nil {
		t.Fatal("want error")
	}
}

func TestTimedOutMatchCountsAsNoMatchAndIsRecorded(t *testing.T) {
	session := NewSession()
	start := time.Now()
	if m := session.Match(catastrophic, pathological()); m != nil {
		t.Fatal("want no match")
	}
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Fatalf("match ran %v", d)
	}
	if !slices.Equal(session.TimedOut, []string{catastrophic.String()}) {
		t.Fatalf("TimedOut = %q", session.TimedOut)
	}
	if !session.IsMatch(MustCompile(`b$`, regexp2.None), pathological()) {
		t.Fatal("later pattern did not run")
	}
}

func TestSpentBudgetStopsFurtherMatches(t *testing.T) {
	session := NewSession()
	session.deadline = time.Now()
	if session.IsMatch(MustCompile(`a`, regexp2.None), "a") {
		t.Fatal("match ran after the budget was spent")
	}
	if got := session.Replace(MustCompile(`a`, regexp2.None), "a", "b"); got != "a" {
		t.Fatalf("Replace = %q", got)
	}
	if !slices.Equal(session.TimedOut, []string{Budget}) {
		t.Fatalf("TimedOut = %q, want budget once", session.TimedOut)
	}
}

func TestMatchesAndGroups(t *testing.T) {
	s := NewSession()
	matches := s.Matches(MustCompile(`(?<d>\d)+`, regexp2.None), "12 3")
	if len(matches) != 2 {
		t.Fatalf("got %d matches", len(matches))
	}
	if got := Captures(matches[0], "d"); !slices.Equal(got, []string{"1", "2"}) {
		t.Fatalf("Captures = %q", got)
	}
	if Group(matches[1], "d") != "3" || !Success(matches[1], "d") || Success(matches[1], "missing") || Group(matches[1], "missing") != "" {
		t.Fatal("group helpers")
	}
}

func TestReplaceExpandsDotNetTokens(t *testing.T) {
	pattern := MustCompile(`(?<w>[a-z]+)(?<d>\d)?`, regexp2.None)
	tests := []struct{ repl, want string }{
		{"${w}-", "ab-c-"},
		{"$1$2.", "ab1.c."},
		{"$12", "$12$12"},
		{"$$&", "$&$&"},
		{"[$&]", "[ab1][c]"},
		{"${nope}$x", "${nope}$x${nope}$x"},
		{"$", "$$"},
	}
	for _, tt := range tests {
		if got := NewSession().Replace(pattern, "ab1c", tt.repl); got != tt.want {
			t.Errorf("Replace(%q) = %q, want %q", tt.repl, got, tt.want)
		}
		if engine, err := pattern.Replace("ab1c", tt.repl, -1, -1); err != nil || engine != tt.want {
			t.Errorf("regexp2 Replace(%q) = %q, %v; the expectation is not .NET's", tt.repl, engine, err)
		}
	}
}

func TestReplaceKeepsNonASCIIAroundMatches(t *testing.T) {
	if got := NewSession().Replace(MustCompile(`é+`, regexp2.None), "aéébéc", "_"); got != "a_b_c" {
		t.Fatalf("got %q", got)
	}
}

func TestReplacerUsesDotNetReplacementSyntax(t *testing.T) {
	s := NewSession()
	r := Replacer{Re: MustCompile(`(?<w>\w+)\.`, regexp2.None), With: "${w} "}
	in := "a.b."
	if !r.TryReplace(s, &in) || in != "a b " {
		t.Fatalf("got %q", in)
	}
}
