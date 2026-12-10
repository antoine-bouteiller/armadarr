package trash_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

const (
	commit = "c2f0a1b3d4e5f60718293a4b5c6d7e8f90a1b2c3"

	profileJSON = `{
  "trash_id": "p1",
  "name": "[SQP] WEB",
  "trash_description": "A profile",
  "trash_score_set": "sqp-1-web-1080p",
  "upgradeAllowed": true,
  "cutoff": "Bluray|WEB-1080p",
  "minFormatScore": 1000,
  "cutoffFormatScore": 10000,
  "minUpgradeFormatScore": 1,
  "language": "Original",
  "items": [
    { "name": "Bluray|WEB-1080p", "allowed": true, "items": ["Bluray-1080p", "WEBDL-1080p"] },
    { "name": "Unknown", "allowed": false }
  ],
  "formatItems": { "Mono": "f1", "Stereo": "f2" }
}`

	// formatSpecs is kept apart so a test can check the guide's bytes come back unchanged.
	formatSpecs = `[
    {"name": "Mono", "implementation": "ReleaseTitleSpecification", "negate": false, "required": true,
      "fields": { "value": "\\bMono\\b" } },
    { "name": "Source", "implementation": "SourceSpecification", "negate": false, "required": false, "fields": { "value": 7 } }
  ]`

	formatJSON = `{
  "trash_id": "f1",
  "trash_scores": { "default": 5, "sqp-1-web-1080p": -10000 },
  "name": "Mono",
  "trash_description": "Mono audio",
  "includeCustomFormatWhenRenaming": true,
  "specifications": ` + formatSpecs + `
}`

	groupJSON = `{
  "name": "[Audio] Channels",
  "trash_id": "g1",
  "trash_description": "Channels",
  "default": "true",
  "custom_formats": [
    { "name": "Mono", "trash_id": "f1", "required": true, "default": true },
    { "name": "Stereo", "trash_id": "f2", "required": false }
  ],
  "quality_profiles": { "include": { "Z profile": "p9", "A profile": "p1" } }
}`

	presetJSON = `{
  "trash_id": "s1",
  "type": "sqp-streaming",
  "qualities": [
    { "quality": "WEBDL-1080p", "min": 12.5, "preferred": 25, "max": 60 },
    { "quality": "SDTV", "min": 5, "preferred": 1999, "max": 2000 }
  ]
}`
)

type entry struct {
	name string
	body string
	typ  byte
}

func file(name, body string) entry { return entry{name: name, body: body, typ: tar.TypeReg} }

// guideFiles has one file of every category for both apps, and the entries the guide holds
// that are not read.
func guideFiles() []entry {
	var files []entry
	for _, app := range []string{"radarr", "sonarr"} {
		base := "Guides-master/docs/json/" + app + "/"
		files = append(files,
			file(base+"quality-profiles/p.json", strings.Replace(profileJSON, `"p1"`, `"`+app+`-p1"`, 1)),
			file(base+"cf/f.json", strings.Replace(formatJSON, `"f1"`, `"`+app+`-f1"`, 1)),
			file(base+"cf-groups/g.json", strings.Replace(groupJSON, `"g1"`, `"`+app+`-g1"`, 1)),
			file(base+"quality-size/s.json", strings.Replace(presetJSON, `"s1"`, `"`+app+`-s1"`, 1)),
		)
	}
	return files
}

// archive builds a gzip tarball like codeload's: the commit is only in the global pax header.
func archive(t *testing.T, comment string, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tarw := tar.NewWriter(gzw)
	if comment != "" {
		header := &tar.Header{
			Typeflag:   tar.TypeXGlobalHeader,
			Name:       "pax_global_header",
			PAXRecords: map[string]string{"comment": comment},
			Format:     tar.FormatPAX,
		}
		if err := tarw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range entries {
		header := &tar.Header{Name: item.name, Typeflag: item.typ, Mode: 0o644, Size: int64(len(item.body))}
		if item.typ != tar.TypeReg {
			header.Size = 0
			header.Linkname = "elsewhere"
		}
		if err := tarw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if item.typ == tar.TypeReg {
			if _, err := tarw.Write([]byte(item.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tarw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func serve(t *testing.T, body []byte) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func download(t *testing.T, body []byte) (*trash.Guide, error) {
	t.Helper()
	return trash.Download(t.Context(), nil, serve(t, body))
}

func TestDownloadDecodesGuide(t *testing.T) {
	t.Parallel()
	// Everything below is in the archive, but none of these paths are read.
	entries := append(guideFiles(),
		file("Guides-master/docs/json/radarr/naming/n.json", "not json"),
		file("Guides-master/docs/json/radarr/quality-profile-groups/q.json", "not json"),
		file("Guides-master/docs/json/radarr/cf/nested/deeper.json", "not json"),
		file("Guides-master/docs/json/radarr/cf/readme.md", "not json"),
		file("Guides-master/docs/json/radarr/cf.json", "not json"),
		file("Guides-master/docs/json/lidarr/cf/l.json", "not json"),
		file("Guides-master/docs/other/radarr/cf/o.json", "not json"),
		entry{name: "Guides-master/docs/json/radarr/cf/link.json", typ: tar.TypeSymlink},
	)

	guide, err := download(t, archive(t, commit, entries))
	if err != nil {
		t.Fatal(err)
	}

	if guide.Commit != commit {
		t.Errorf("Commit = %q, want %q", guide.Commit, commit)
	}
	want := trash.Kind{
		Profiles: map[string]trash.Profile{"radarr-p1": {
			ID: "radarr-p1", Name: "[SQP] WEB", Description: "A profile", ScoreSet: "sqp-1-web-1080p",
			UpgradeAllowed: true, Cutoff: "Bluray|WEB-1080p", MinFormatScore: 1000, CutoffFormatScore: 10000,
			MinUpgradeFormatScore: 1, Language: "Original",
			Items: []trash.Item{
				{Name: "Bluray|WEB-1080p", Allowed: true, Items: []string{"Bluray-1080p", "WEBDL-1080p"}},
				{Name: "Unknown"},
			},
			FormatItems: map[string]string{"Mono": "f1", "Stereo": "f2"},
		}},
		Formats: map[string]trash.Format{"radarr-f1": {
			ID: "radarr-f1", Name: "Mono", Description: "Mono audio", IncludeInRename: true,
			Scores:         map[string]int{"default": 5, "sqp-1-web-1080p": -10000},
			Specifications: json.RawMessage(formatSpecs),
		}},
		Groups: map[string]trash.Group{"radarr-g1": {
			ID: "radarr-g1", Name: "[Audio] Channels", Description: "Channels", Default: true,
			Formats: []trash.GroupFormat{
				{ID: "f1", Name: "Mono", Required: true, Default: true},
				{ID: "f2", Name: "Stereo"},
			},
			Profiles: []string{"p1", "p9"},
		}},
		Presets: map[string]trash.Preset{"sqp-streaming": {
			ID: "radarr-s1", Type: "sqp-streaming",
			Qualities: []trash.Quality{
				{Name: "WEBDL-1080p", Min: 12.5, Preferred: 25, Max: 60},
				{Name: "SDTV", Min: 5, Preferred: 1999, Max: 2000},
			},
		}},
	}
	if !reflect.DeepEqual(guide.Movie, want) {
		t.Errorf("Movie =\n%+v\nwant\n%+v", guide.Movie, want)
	}
	if _, ok := guide.Series.Profiles["sonarr-p1"]; !ok || len(guide.Series.Formats) != 1 ||
		len(guide.Series.Groups) != 1 || len(guide.Series.Presets) != 1 {
		t.Errorf("Series = %+v, want the sonarr files", guide.Series)
	}
}

func TestDownloadGroupDefaultOnlyWhenTrueString(t *testing.T) {
	t.Parallel()
	for name, field := range map[string]string{
		"absent": ``,
		"false":  `"default": "false",`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := guideFiles()
			files[2].body = strings.Replace(groupJSON, `"default": "true",`, field, 1)
			guide, err := download(t, archive(t, commit, files))
			if err != nil {
				t.Fatal(err)
			}
			if guide.Movie.Groups["g1"].Default {
				t.Error("group is default")
			}
		})
	}
}

func TestDownloadRejectsInvalidArchives(t *testing.T) {
	t.Parallel()
	valid := archive(t, commit, guideFiles())
	replace := func(index int, body string) []entry {
		files := guideFiles()
		files[index].body = body
		return files
	}
	corrupt := bytes.Clone(valid)
	corrupt[len(corrupt)-8] ^= 0xff // the CRC of the gzip trailer

	tests := map[string][]byte{
		"no trailer":                     valid[:len(valid)-8],
		"cut in the trailer":             valid[:len(valid)-3],
		"cut in the data":                valid[:len(valid)/2],
		"bad trailer checksum":           corrupt,
		"not gzip":                       []byte("<html>rate limited</html>"),
		"empty":                          nil,
		"no commit":                      archive(t, "", guideFiles()),
		"profile with wrong item type":   archive(t, commit, replace(0, strings.Replace(profileJSON, `"allowed": true`, `"allowed": "yes"`, 1))),
		"profile with wrong cutoff type": archive(t, commit, replace(0, strings.Replace(profileJSON, `"cutoff": "Bluray|WEB-1080p"`, `"cutoff": 5`, 1))),
		"malformed json":                 archive(t, commit, replace(0, `{"trash_id": `)),
		"naming with non-string template": archive(t, commit, append(guideFiles(),
			file("Guides-master/docs/json/radarr/naming/radarr-naming.json", `{"file":{"standard":42}}`))),
		"profile without id":   archive(t, commit, replace(0, strings.Replace(profileJSON, `"trash_id": "p1",`, ``, 1))),
		"format without specs": archive(t, commit, replace(1, strings.Replace(formatJSON, `"specifications"`, `"x"`, 1))),
		"group without name":   archive(t, commit, replace(2, strings.Replace(groupJSON, `"name": "[Audio] Channels",`, ``, 1))),
		"preset without type":  archive(t, commit, replace(3, strings.Replace(presetJSON, `"type": "sqp-streaming",`, ``, 1))),
		"duplicate id": archive(t, commit, append(guideFiles(),
			file("Guides-master/docs/json/radarr/cf/copy.json", strings.Replace(formatJSON, `"f1"`, `"radarr-f1"`, 1)))),
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if guide, err := download(t, body); err == nil {
				t.Errorf("got guide %+v, want an error", guide)
			}
		})
	}
}

func TestDownloadRejectsStatusOtherThanOK(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "gone", http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	if _, err := trash.Download(t.Context(), nil, server.URL); err == nil {
		t.Error("got no error for a 404")
	}
}

func TestDownloadStopsAtCompressedLimit(t *testing.T) {
	t.Parallel()
	// A valid gzip stream whose one skipped entry is incompressible, so its compressed size is
	// above the limit.
	size := int64(trash.MaxCompressedBytes) + 1<<20
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		gzw, _ := gzip.NewWriterLevel(w, gzip.NoCompression)
		tarw := tar.NewWriter(gzw)
		_ = tarw.WriteHeader(&tar.Header{Name: "Guides-master/big.bin", Typeflag: tar.TypeReg, Mode: 0o644, Size: size})
		noise := rand.NewChaCha8([32]byte{1})
		_, _ = io.CopyN(tarw, noise, size)
		_ = tarw.Close()
		_ = gzw.Close()
	}))
	t.Cleanup(server.Close)

	_, err := trash.Download(t.Context(), nil, server.URL)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Errorf("err = %v, want the size limit", err)
	}
}

func TestDownloadStopsWhenContextEnds(t *testing.T) {
	t.Parallel()
	valid := archive(t, commit, guideFiles())
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(valid[:len(valid)/2])
		w.(http.Flusher).Flush()
		<-release // the rest never comes
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := trash.Download(ctx, nil, server.URL); err == nil {
		t.Error("got no error for a stalled download")
	}
}

func TestDownloadAcceptsSparseArchive(t *testing.T) {
	t.Parallel()
	only := []entry{file("Guides-master/docs/json/radarr/quality-profiles/p.json", profileJSON)}

	guide, err := download(t, archive(t, commit, only))
	if err != nil {
		t.Fatal(err)
	}
	if guide.Commit != commit || len(guide.Movie.Profiles) != 1 {
		t.Errorf("guide = %+v, want the profile and commit", guide)
	}
	if len(guide.Series.Profiles)+len(guide.Series.Formats)+len(guide.Movie.Presets) != 0 {
		t.Errorf("guide = %+v, want the other categories empty", guide)
	}
}

func TestDownloadKeepsProfileWithoutCutoffOrItems(t *testing.T) {
	t.Parallel()
	body := `{"trash_id": "p2", "name": "Broken"}`
	files := append(guideFiles(), file("Guides-master/docs/json/radarr/quality-profiles/broken.json", body))

	guide, err := download(t, archive(t, commit, files))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := guide.Movie.Profiles["p2"]
	if !ok || got.Name != "Broken" || got.Cutoff != "" || len(got.Items) != 0 {
		t.Errorf("profile = %+v, ok = %v, want p2 kept with no cutoff or items", got, ok)
	}
}
