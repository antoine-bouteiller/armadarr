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
	re, err := Compile(`a`, regexp2.IgnoreCase)
	if err != nil {
		t.Fatal(err)
	}
	if re.MatchTimeout != MatchTimeout {
		t.Fatalf("MatchTimeout = %v, want %v", re.MatchTimeout, MatchTimeout)
	}
	if ok, _ := re.MatchString("A"); !ok {
		t.Fatal("IgnoreCase not applied")
	}
}

func TestCompileRejectsInvalidPattern(t *testing.T) {
	if _, err := Compile(`(`, regexp2.None); err == nil {
		t.Fatal("want error")
	}
}

func TestTimedOutMatchCountsAsNoMatchAndIsRecorded(t *testing.T) {
	s := NewSession()
	start := time.Now()
	if m := s.Match(catastrophic, pathological()); m != nil {
		t.Fatal("want no match")
	}
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Fatalf("match ran %v", d)
	}
	if !slices.Equal(s.TimedOut, []string{catastrophic.String()}) {
		t.Fatalf("TimedOut = %q", s.TimedOut)
	}
	if !s.IsMatch(MustCompile(`b$`, regexp2.None), pathological()) {
		t.Fatal("later pattern did not run")
	}
}

func TestSpentBudgetStopsFurtherMatches(t *testing.T) {
	s := NewSession()
	s.deadline = time.Now()
	if s.IsMatch(MustCompile(`a`, regexp2.None), "a") {
		t.Fatal("match ran after the budget was spent")
	}
	if got := s.Replace(MustCompile(`a`, regexp2.None), "a", "b"); got != "a" {
		t.Fatalf("Replace = %q", got)
	}
	if !slices.Equal(s.TimedOut, []string{Budget}) {
		t.Fatalf("TimedOut = %q, want budget once", s.TimedOut)
	}
}

func TestMatchesAndGroups(t *testing.T) {
	s := NewSession()
	ms := s.Matches(MustCompile(`(?<d>\d)+`, regexp2.None), "12 3")
	if len(ms) != 2 {
		t.Fatalf("got %d matches", len(ms))
	}
	if got := Captures(ms[0], "d"); !slices.Equal(got, []string{"1", "2"}) {
		t.Fatalf("Captures = %q", got)
	}
	if Group(ms[1], "d") != "3" || !Success(ms[1], "d") || Success(ms[1], "missing") || Group(ms[1], "missing") != "" {
		t.Fatal("group helpers")
	}
}

func TestReplaceExpandsDotNetTokens(t *testing.T) {
	re := MustCompile(`(?<w>[a-z]+)(?<d>\d)?`, regexp2.None)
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
		if got := NewSession().Replace(re, "ab1c", tt.repl); got != tt.want {
			t.Errorf("Replace(%q) = %q, want %q", tt.repl, got, tt.want)
		}
		if engine, err := re.Replace("ab1c", tt.repl, -1, -1); err != nil || engine != tt.want {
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
