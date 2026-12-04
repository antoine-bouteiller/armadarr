package movie

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

type fixtureValue[T any] struct {
	input string
	want  T
}

func runFixtureValues[T any](t *testing.T, method string, cases []fixtureValue[T], check func(*rx.Session, string, T) error) {
	t.Helper()
	for _, tc := range cases {
		runFixture(t, method, tc.input, func(s *rx.Session) error {
			return check(s, tc.input, tc.want)
		})
	}
}

func runFixtureInputs(t *testing.T, method string, inputs []string, check func(*rx.Session, string) error) {
	t.Helper()
	for _, input := range inputs {
		runFixture(t, method, input, func(s *rx.Session) error {
			return check(s, input)
		})
	}
}

func runFixture(t *testing.T, method, input string, check func(*rx.Session) error) {
	t.Helper()
	t.Run(input, func(t *testing.T) {
		fixture, methodName, _ := strings.Cut(method, ".")
		for _, key := range []string{fixture + ".cs", fixture + ".cs#" + methodName} {
			if reason, ok := skippedFixtures[key]; ok {
				t.Fatalf("remove ported fixture %s from skip list: %s", key, reason)
			}
		}
		session := rx.NewSession()
		err := check(session)
		if reason, ok := skippedCases[method+"/"+input]; ok {
			if err == nil {
				t.Fatal("remove from skip list: " + reason)
			}
			t.Logf("skip-listed: %s (%v)", reason, err)
		} else if err != nil {
			t.Error(err)
		}
		if len(session.TimedOut) > 0 {
			t.Errorf("unexpected match timeout: %q", session.TimedOut)
		}
	})
}

func equal[T comparable](got, want T) error {
	if got != want {
		return fmt.Errorf("got %#v, want %#v", got, want)
	}
	return nil
}

func movieValue[T comparable](isDir bool, value func(Info) T) func(*rx.Session, string, T) error {
	return func(s *rx.Session, input string, want T) error {
		info, ok := parseMovieTitle(s, input, isDir)
		if !ok {
			return fmt.Errorf("movie did not parse; want %#v", want)
		}
		return equal(value(info), want)
	}
}

type movieDetails struct {
	title, group, edition string
	year                  int
	checkYear             bool
}

func assertMovieDetails(s *rx.Session, input string, want movieDetails) error {
	info, ok := Parse(s, input)
	if !ok {
		return fmt.Errorf("movie did not parse; want %+v", want)
	}
	if info.Titles[0] != want.title || (want.checkYear && info.Year != want.year) ||
		(want.group != "" && info.ReleaseGroup != want.group) || (want.group == "" && info.Edition != want.edition) {
		return fmt.Errorf("got title %q, year %d, group %q, edition %q; want %+v", info.Titles[0], info.Year, info.ReleaseGroup, info.Edition, want)
	}
	return nil
}

func assertAlternativeTitles(s *rx.Session, input string, want []string) error {
	info, ok := parseMovieTitle(s, input, true)
	if !ok || !slices.Equal(info.Titles, want) {
		return fmt.Errorf("got titles %q, want %q", info.Titles, want)
	}
	return nil
}

func assertCleanParsedTitle(s *rx.Session, input, want string) error {
	return movieValue(false, func(info Info) string { return CleanTitle(info.Titles[0]) })(s, input, CleanTitle(want))
}

func assertRejectedMovie(s *rx.Session, input string) error {
	if info, ok := Parse(s, input); ok {
		return fmt.Errorf("unexpected movie: %+v", info)
	}
	return nil
}

func assertReleaseGroup(s *rx.Session, input, want string) error {
	return equal(parseReleaseGroup(s, input), want)
}

func assertCleanTitle(_ *rx.Session, input, want string) error {
	return equal(CleanTitle(input), want)
}

func assertCleanTitleFormats(formats []string, want func(string) string) func(*rx.Session, string) error {
	return func(_ *rx.Session, word string) error {
		for _, format := range formats {
			input := fmt.Sprintf(format, word)
			if err := equal(CleanTitle(input), want(word)); err != nil {
				return fmt.Errorf("%q: %w", input, err)
			}
		}
		return nil
	}
}

func assertMovieLanguages(isDir bool, count int, want ...int) func(*rx.Session, string) error {
	return func(s *rx.Session, input string) error {
		info, ok := parseMovieTitle(s, input, isDir)
		if !ok {
			return fmt.Errorf("movie did not parse; want languages %v", want)
		}
		if count != 0 && len(info.Languages) != count {
			return fmt.Errorf("got languages %v, want %d languages including %v", info.Languages, count, want)
		}
		return assertContainsLanguages(info.Languages, want)
	}
}

func assertParsedLanguages(first bool, want ...int) func(*rx.Session, string) error {
	return func(s *rx.Session, input string) error {
		got := parseLanguages(s, input)
		if first {
			return equal(got[0], want[0])
		}
		return assertContainsLanguages(got, want)
	}
}

func assertContainsLanguages(got, want []int) error {
	for _, id := range want {
		if !slices.Contains(got, id) {
			return fmt.Errorf("got languages %v, want to contain %v", got, want)
		}
	}
	return nil
}

func assertISOLanguage(want int) func(*rx.Session, string) error {
	return func(_ *rx.Session, input string) error {
		got := findISOLanguage(input)
		if want == -1 {
			if got != nil {
				return fmt.Errorf("got language %+v, want none", got)
			}
			return nil
		}
		if got == nil {
			return fmt.Errorf("got no language, want ID %d", want)
		}
		return equal(got.id, want)
	}
}

type qualityExpectation struct {
	source, resolution, modifier int
	proper                       bool
}

func assertQuality(s *rx.Session, input string, want qualityExpectation) error {
	got := parseQuality(s, input)
	version := 1
	if want.proper {
		version = 2
	}
	if got.Quality.Source != want.source || (want.resolution != 0 && got.Quality.Resolution != want.resolution) ||
		(want.modifier != 0 && got.Quality.Modifier != want.modifier) || got.Revision.Version != version {
		return fmt.Errorf("got quality %+v and revision %+v, want %+v", got.Quality, got.Revision, want)
	}
	return nil
}

func assertOtherSource(_ *rx.Session, input string, want qualityExpectation) error {
	for _, sep := range []string{"-", ".", " ", "_"} {
		session := rx.NewSession()
		name := "My series S01E01 " + strings.ReplaceAll(input, " ", sep)
		if err := assertQuality(session, name, want); err != nil {
			return fmt.Errorf("%q: %w", name, err)
		}
		if len(session.TimedOut) > 0 {
			return fmt.Errorf("%q timed out: %q", name, session.TimedOut)
		}
	}
	return nil
}

func assertQualityDetection(source, resolution detectionSource) func(*rx.Session, string) error {
	return func(s *rx.Session, input string) error {
		got := parseQuality(s, input)
		if got.sourceDetection != source || got.resolutionDetection != resolution {
			return fmt.Errorf("got detection sources (%d, %d), want (%d, %d)", got.sourceDetection, got.resolutionDetection, source, resolution)
		}
		return nil
	}
}

func qualityValue[T comparable](value func(QualityModel) T) func(*rx.Session, string, T) error {
	return func(s *rx.Session, input string, want T) error {
		return equal(value(parseQuality(s, input)), want)
	}
}
