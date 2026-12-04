package series

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

type fixtureCheck struct {
	s      *rx.Session
	errors []string
}

func runFixture(t *testing.T, upstream, input string, check func(*fixtureCheck)) {
	t.Helper()
	t.Run(input, func(t *testing.T) {
		fixture, method, _ := strings.Cut(upstream, ".")
		if reason, skipped := skippedFixtures[fixture+".cs"]; skipped {
			t.Fatalf("fixture %s is listed as out of scope: %s", fixture, reason)
		}
		if reason, skipped := skippedFixtures[fixture+".cs#"+method]; skipped {
			t.Fatalf("fixture method %s is listed as out of scope: %s", upstream, reason)
		}
		result := &fixtureCheck{s: rx.NewSession()}
		check(result)
		key := upstream + "/" + input
		if reason, skipped := skippedCases[key]; skipped {
			if len(result.errors) == 0 {
				t.Fatalf("remove from skip list: %s", key)
			}
			t.Logf("known divergence: %s: %s; %s", key, reason, strings.Join(result.errors, "; "))
			return
		}
		for _, err := range result.errors {
			t.Error(err)
		}
		if len(result.errors) != 0 && len(result.s.TimedOut) != 0 {
			t.Logf("timed out: %v", result.s.TimedOut)
		}
	})
}

func wantEqual[T comparable](f *fixtureCheck, field string, got, want T) {
	if got != want {
		f.errors = append(f.errors, fmt.Sprintf("%s = %v; want %v", field, got, want))
	}
}

func wantSlice[T comparable](f *fixtureCheck, field string, got, want []T) {
	if !slices.Equal(got, want) {
		f.errors = append(f.errors, fmt.Sprintf("%s = %v; want %v", field, got, want))
	}
}

func wantEquivalent[T cmp.Ordered](f *fixtureCheck, field string, got, want []T) {
	got, want = slices.Clone(got), slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	wantSlice(f, field, got, want)
}

func wantContains[T comparable](f *fixtureCheck, field string, got []T, want T) {
	if !slices.Contains(got, want) {
		f.errors = append(f.errors, fmt.Sprintf("%s = %v; want to contain %v", field, got, want))
	}
}

func wantFirst[T comparable](f *fixtureCheck, field string, got []T, want T) {
	if len(got) > 0 {
		wantEqual(f, field, got[0], want)
	} else {
		f.errors = append(f.errors, field+" is empty")
	}
}

func wantValue[T comparable](f *fixtureCheck, field string, got *T, want T) {
	if got == nil {
		f.errors = append(f.errors, field+" is nil")
	} else {
		wantEqual(f, field, *got, want)
	}
}

func fixtureTitle(f *fixtureCheck, title string) Info {
	result, ok := ParseTitle(f.s, title)
	wantEqual(f, "ParseTitle success", ok, true)
	return result
}

func osAgnostic(name string) string {
	if len(name) > 2 && name[1] == ':' {
		name = "/" + strings.ReplaceAll(name, ":", "")
	}
	return strings.ReplaceAll(name, "\\", "/")
}

func xmlRelease(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r <= 0xd7ff || r >= 0xe000 && r <= 0xfffd {
			return r
		}
		return -1
	}, name)
}

func expandDate(title string, date time.Time) string {
	return strings.NewReplacer("{year}", date.Format("2006"), "{month}", date.Format("01"), "{day}", date.Format("02")).Replace(title)
}

func languageID(name string) int {
	for id, candidate := range languageNames {
		if candidate == name {
			return id
		}
	}
	panic("unknown fixture language: " + name)
}
