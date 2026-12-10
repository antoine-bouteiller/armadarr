package trash

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
)

const (
	// URL is the master branch of the TRaSH Guides repository as a gzip tarball.
	URL = "https://codeload.github.com/TRaSH-Guides/Guides/tar.gz/refs/heads/master"

	// Timeout bounds the whole download, including the decoding of the stream.
	Timeout = 2 * time.Minute
	// MaxCompressedBytes bounds the bytes read from the response body.
	MaxCompressedBytes = 100_000_000
)

// categories are the directories of docs/json/<app> the guide is read from. The archive holds
// others, such as dummy-files, which are not read.
const (
	categoryFormats  = "cf"
	categoryGroups   = "cf-groups"
	categoryProfiles = "quality-profiles"
	categoryPresets  = "quality-size"
	categoryNaming   = "naming"
)

// Download fetches the guide archive at url and decodes it as it streams. It fails when the
// download takes longer than Timeout or the body exceeds MaxCompressedBytes, when the archive
// is truncated or corrupt, or has no commit in its global pax header. A kind or category the
// archive does not hold is empty, not an error. A nil client is http.DefaultClient.
func Download(ctx context.Context, client *http.Client, url string) (*Guide, error) {
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("trash: build request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("trash: download guide: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("trash: download guide: unexpected status %s", resp.Status)
	}

	guide, err := decodeArchive(&limitedReader{r: resp.Body, left: MaxCompressedBytes})
	if err != nil {
		return nil, fmt.Errorf("trash: decode guide: %w", err)
	}
	return guide, nil
}

var errTooLarge = fmt.Errorf("archive exceeds %d compressed bytes", MaxCompressedBytes)

// limitedReader fails, rather than ends, when more than left bytes are read, so an oversized
// archive is not mistaken for a truncated one.
type limitedReader struct {
	r    io.Reader
	left int64
}

func (l *limitedReader) Read(buf []byte) (int, error) {
	if l.left <= 0 {
		// Read one byte more to tell a body of exactly the limit from a longer one.
		var one [1]byte
		n, err := l.r.Read(one[:])
		if n > 0 {
			return 0, errTooLarge
		}
		return 0, err
	}
	if int64(len(buf)) > l.left {
		buf = buf[:l.left]
	}
	n, err := l.r.Read(buf)
	l.left -= int64(n)
	return n, err
}

func decodeArchive(body io.Reader) (*Guide, error) {
	gzr, err := gzip.NewReader(body)
	if err != nil {
		return nil, fmt.Errorf("gzip: %w", err)
	}
	build := newBuilder()
	tarr := tar.NewReader(gzr)
	for {
		header, err := tarr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("tar: %w", err)
		}
		if header.Typeflag == tar.TypeXGlobalHeader {
			if comment, ok := header.PAXRecords["comment"]; ok {
				build.guide.Commit = comment
			}
			continue
		}
		if err := build.add(header, tarr); err != nil {
			return nil, err
		}
	}
	// The tar ends before the gzip stream does. Reading on to its end verifies the gzip checksum
	// and length, which a truncated download lacks.
	//nolint:gosec // bounded by the compressed limit and the download timeout
	if _, err := io.Copy(io.Discard, gzr); err != nil {
		return nil, fmt.Errorf("gzip: %w", err)
	}
	return build.finish()
}

type builder struct {
	guide *Guide
}

func newBuilder() *builder {
	return &builder{guide: &Guide{
		Movie:  newKind(),
		Series: newKind(),
	}}
}

func newKind() Kind {
	return Kind{
		Profiles: map[string]Profile{},
		Formats:  map[string]Format{},
		Groups:   map[string]Group{},
		Presets:  map[string]Preset{},
	}
}

// add decodes the entry when it is a JSON file directly in one of the categories of docs/json/radarr or
// docs/json/sonarr, and skips it otherwise.
func (build *builder) add(header *tar.Header, content io.Reader) error {
	if header.Typeflag != tar.TypeReg {
		return nil
	}
	// The first element is the archive's top folder, Guides-master.
	_, name, _ := strings.Cut(header.Name, "/")
	parts := strings.Split(name, "/")
	if len(parts) != 5 || parts[0] != "docs" || parts[1] != "json" || path.Ext(parts[4]) != ".json" {
		return nil
	}
	var kind *Kind
	switch parts[2] {
	case "radarr":
		kind = &build.guide.Movie
	case "sonarr":
		kind = &build.guide.Series
	default:
		return nil
	}
	category := parts[3]
	if category == categoryNaming && parts[4] != parts[2]+"-naming.json" {
		return nil
	}
	if category != categoryFormats && category != categoryGroups &&
		category != categoryProfiles && category != categoryPresets && category != categoryNaming {
		return nil
	}

	data, err := io.ReadAll(content)
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	if err := decodeInto(kind, parts[2], category, data); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func decodeInto(kind *Kind, app, category string, data []byte) error {
	switch category {
	case categoryNaming:
		naming, err := decodeNaming(app, data)
		kind.Naming = naming
		return err
	case categoryProfiles:
		return put(kind.Profiles, data, decodeProfile, func(p Profile) string { return p.ID })
	case categoryFormats:
		return put(kind.Formats, data, decodeFormat, func(f Format) string { return f.ID })
	case categoryGroups:
		return put(kind.Groups, data, decodeGroup, func(g Group) string { return g.ID })
	default:
		return put(kind.Presets, data, decodePreset, func(p Preset) string { return p.Type })
	}
}

func put[T any](into map[string]T, data []byte, decode func([]byte) (T, error), key func(T) string) error {
	value, err := decode(data)
	if err != nil {
		return err
	}
	if _, dup := into[key(value)]; dup {
		return fmt.Errorf("duplicate %q", key(value))
	}
	into[key(value)] = value
	return nil
}

func (build *builder) finish() (*Guide, error) {
	if build.guide.Commit == "" {
		return nil, errors.New("global pax header has no commit comment")
	}
	return build.guide, nil
}
