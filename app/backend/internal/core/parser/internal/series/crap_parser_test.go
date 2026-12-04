package series

import (
	"crypto/md5" //nolint:gosec // Fixture constructs legacy MD5-shaped filenames.
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

func TestNotParseCrap(t *testing.T) {
	for _, tc := range []struct {
		title string
	}{
		{"76El6LcgLzqb426WoVFg1vVVVGx4uCYopQkfjmLe"},
		{"Vrq6e1Aba3U amCjuEgV5R2QvdsLEGYF3YQAQkw8"},
		{"TDAsqTea7k4o6iofVx3MQGuDK116FSjPobMuh8oB"},
		{"yp4nFodAAzoeoRc467HRh1mzuT17qeekmuJ3zFnL"},
		{"oxXo8S2272KE1 lfppvxo3iwEJBrBmhlQVK1gqGc"},
		{"dPBAtu681Ycy3A4NpJDH6kNVQooLxqtnsW1Umfiv"},
		{"password - \"bdc435cb-93c4-4902-97ea-ca00568c3887.337\" yEnc"},
		{"185d86a343e39f3341e35c4dad3f9959"},
		{"ba27283b17c00d01193eacc02a8ba98eeb523a76"},
		{"45a55debe3856da318cc35882ad07e43cd32fd15"},
		{"86420f8ee425340d8894bf3bc636b66404b95f18"},
		{"ce39afb7da6cf7c04eba3090f0a309f609883862"},
		{"THIS SHOULD NEVER PARSE"},
		{"Vh1FvU3bJXw6zs8EEUX4bMo5vbbMdHghxHirc.mkv"},
		{"0e895c37245186812cb08aab1529cf8ee389dd05.mkv"},
		{"08bbc153931ce3ca5fcafe1b92d3297285feb061.mkv"},
		{"185d86a343e39f3341e35c4dad3ff159"},
		{"ah63jka93jf0jh26ahjas961.mkv"},
		{"qrdSD3rYzWb7cPdVIGSn4E7"},
		{"QZC4HDl7ncmzyUj9amucWe1ddKU1oFMZDd8r0dEDUsTd"},
		{"abc.xyz.af6021c37f7852"},
		{"e096aeb3c2c0483a96f5b32fc6d10ff5"},
		{"_unpack e096aeb3c2c0483a96f5b32fc6d10ff5.mkv"},
	} {
		runFixture(t, "CrapParserFixture.should_not_parse_crap", tc.title, func(f *fixtureCheck) {
			_, ok := ParseTitle(f.s, tc.title)
			wantEqual(f, "parse success", ok, false)
		})
	}
}

func TestParseUnknownFormatsWithoutError(t *testing.T) {
	for _, tc := range []struct {
		title string
	}{
		{"علم نف) أ.دعادل الأبيض ٢٠٢٤ ٣ ٣"},
		{"ror-240618_1007-1022-"},
	} {
		runFixture(t, "CrapParserFixture.should_parse_unknown_formats_without_error", tc.title, func(f *fixtureCheck) {
			fixtureTitle(f, tc.title)
		})
	}
}

func TestNotParseMd5(t *testing.T) {
	runFixture(t, "CrapParserFixture.should_not_parse_md5", "CRAPPY TEST SEED", func(check *fixtureCheck) {
		hash := "CRAPPY TEST SEED"
		for range 100 {
			sum := md5.Sum([]byte(hash)) //nolint:gosec // Upstream MD5-shaped names must be rejected, not authenticated.
			hash = strings.ToUpper(hex.EncodeToString(sum[:]))
			_, ok := ParseTitle(rx.NewSession(), hash)
			wantEqual(check, hash, ok, false)
		}
	})
}

func TestNotParseRandom(t *testing.T) {
	for _, tc := range []struct {
		length int
	}{
		{32},
		{40},
	} {
		runFixture(t, "CrapParserFixture.should_not_parse_random", fmt.Sprint(tc.length), func(check *fixtureCheck) {
			const charset = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
			random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // Reproducible test input, not a security-sensitive random value.
			for range 500 {
				name := make([]byte, tc.length)
				for i := range name {
					name[i] = charset[random.IntN(len(charset))]
				}
				_, ok := ParseTitle(rx.NewSession(), string(name))
				wantEqual(check, string(name), ok, false)
			}
		})
	}
}

func TestNotParseFileNameWithoutProperSpacing(t *testing.T) {
	for _, tc := range []struct {
		fileName string
	}{
		{"theseriestitle1618finale"},
	} {
		runFixture(t, "CrapParserFixture.should_not_parse_file_name_without_proper_spacing", tc.fileName, func(f *fixtureCheck) {
			_, ok := ParseTitle(f.s, tc.fileName)
			wantEqual(f, "parse success", ok, false)
		})
	}
}

func TestNotParseInvalidReleaseName(t *testing.T) {
	for _, tc := range []struct {
		fileName string
	}{
		{"Series Title (2018) Complete 360p HDTV AAC H.264-NEXT"},
	} {
		runFixture(t, "CrapParserFixture.should_not_parse_invalid_release_name", tc.fileName, func(f *fixtureCheck) {
			_, ok := ParseTitle(f.s, tc.fileName)
			wantEqual(f, "parse success", ok, false)
		})
	}
}

func TestNotParseSpecialWithPartNumber(t *testing.T) {
	for _, tc := range []struct {
		fileName string
	}{
		{"Specials/Series - Episode Title (part 1)"},
	} {
		runFixture(t, "CrapParserFixture.should_not_parse_special_with_part_number", tc.fileName, func(f *fixtureCheck) {
			_, ok := ParseTitle(f.s, tc.fileName)
			wantEqual(f, "parse success", ok, false)
		})
	}
}
