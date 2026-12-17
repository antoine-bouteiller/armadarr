package translate_test

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/translate"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

type engineFunc func(context.Context, string, string, []string) ([]string, error)

func (fn engineFunc) Translate(ctx context.Context, from, to string, texts []string) ([]string, error) {
	return fn(ctx, from, to, texts)
}

// File receives the three surviving cues after stripping. Nonconsecutive numbers
// make accidental renumbering visible at this boundary.
const stripped = "1\n00:00:01,125 --> 00:00:02,345\nBonjour\n\n" +
	"3\n00:00:03,002 --> 00:00:04,900\nAu revoir\nÀ demain\n\n" +
	"7\n00:00:05,100 --> 00:00:06,001\nMerci\n"

func TestFileTranslatesOnlyTheSurvivingCueText(t *testing.T) {
	calls := 0
	engine := engineFunc(func(_ context.Context, from, to string, texts []string) ([]string, error) {
		calls++
		if from != "fr" || to != "en" || !slices.Equal(texts, []string{"Bonjour", "Au revoir\nÀ demain", "Merci"}) {
			t.Fatalf("engine received (%q, %q, %q)", from, to, texts)
		}
		return []string{"Good morning", "Goodbye\nSee you tomorrow", "Thank you"}, nil
	})
	result, err := translate.File(t.Context(), engine, []byte(stripped), "fr", "en")
	if err != nil || calls != 1 {
		t.Fatalf("File returned %v after %d calls; want success after one call", err, calls)
	}
	cues, err := transcoding.ParseSRT(result)
	want := []transcoding.Cue{
		{Number: 1, Start: 1125 * time.Millisecond, End: 2345 * time.Millisecond, Text: "Good morning"},
		{Number: 3, Start: 3002 * time.Millisecond, End: 4900 * time.Millisecond, Text: "Goodbye\nSee you tomorrow"},
		{Number: 7, Start: 5100 * time.Millisecond, End: 6001 * time.Millisecond, Text: "Thank you"},
	}
	if err != nil || !reflect.DeepEqual(cues, want) {
		t.Fatalf("reparsed cues = %+v, %v; want %+v", cues, err, want)
	}
}

func TestFileRejectsMalformedOrEmptyStrippedSourceBeforeCallingEngine(t *testing.T) {
	engine := engineFunc(func(context.Context, string, string, []string) ([]string, error) {
		t.Fatal("engine called for invalid input")
		return nil, nil
	})
	for name, source := range map[string][]byte{
		"all annotations stripped": nil,
		"malformed final cue":      []byte(stripped + "\n4\n00:00:06,010 --> 00:00:07,000\n"),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := translate.File(t.Context(), engine, source, "fr", "en")
			if got != nil || err == nil {
				t.Fatalf("File returned %q, %v; want no artifact and an error", got, err)
			}
		})
	}
}

func TestFileRejectsOutputThatChangesCueStructure(t *testing.T) {
	for name, output := range map[string][]string{
		"same total but wrong line count per cue": {"One\nTwo", "Three", "Four"},
		"too few cues":         {"One", "Two\nThree"},
		"CR":                   {"One\r", "Two\nThree", "Four"},
		"whitespace-only line": {"One", "Two\n \t", "Four"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			engine := engineFunc(func(context.Context, string, string, []string) ([]string, error) {
				calls++
				return output, nil
			})
			got, err := translate.File(t.Context(), engine, []byte(stripped), "fr", "en")
			if got != nil || err == nil || calls != 1 {
				t.Fatalf("File returned %q, %v after %d calls; want no artifact after one call", got, err, calls)
			}
		})
	}
}
