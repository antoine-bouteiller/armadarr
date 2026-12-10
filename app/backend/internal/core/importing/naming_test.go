package importing

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

// Compare against successful Radarr and Sonarr imports, not preview examples.
func TestRenderNameReferenceImports(t *testing.T) {
	refs := loadNamingReference(t)
	movieTemplates, seriesTemplates := loadNamingGuide(t)
	output := refs.Media.Output.snapshot(t)
	refMovie := refs.Movie
	movie := fileMatch{
		Movie: &grabbing.CatalogMovie{Movie: library.Movie{Title: refMovie.Catalog.title()}},
		Parsed: grabbing.ParsedRelease{Kind: library.MediaMovie, Movie: &parser.Movie{
			Quality: refMovie.Release.quality(), Edition: refMovie.Release.Edition, ReleaseGroup: refMovie.Release.ReleaseGroup,
		}},
	}
	var formats []string
	for _, format := range refMovie.Release.CustomFormats {
		if format.IncludeInRename {
			formats = append(formats, format.Name)
		}
	}
	checkNamingKeys(t, movieTemplates.File, refMovie.FileNames)
	for key, template := range movieTemplates.File {
		t.Run("movie/"+key, func(t *testing.T) {
			got, err := renderName(profiles.Naming{Movie: template}, movie, "", refMovie.Release.SourceFileName, output, formats)
			if want := refMovie.FileNames[key]; err != nil || got != want {
				t.Fatalf("renderName() = %q, %v; want %q", got, err, want)
			}
		})
	}

	checkNamingKeys(t, seriesTemplates.Episodes, refs.Episodes)
	checkNamingKeys(t, seriesTemplates.Season, refs.Season)
	for kind, templates := range seriesTemplates.Episodes {
		refEpisode := refs.Episodes[kind]
		show := refEpisode.match(t, library.SeriesType(kind))
		checkNamingKeys(t, templates, refEpisode.RelativePaths)
		for key, template := range templates {
			t.Run(kind+"/"+key, func(t *testing.T) {
				selected := profiles.Naming{Season: seriesTemplates.Season["default"]}
				switch show.Series.SeriesType {
				case library.SeriesStandard:
					selected.Standard = template
				case library.SeriesDaily:
					selected.Daily = template
				case library.SeriesAnime:
					selected.Anime = template
				default:
					t.Fatalf("unexpected guide series type %q", kind)
				}
				got, err := renderName(selected, show, "", refEpisode.Release.SourceFileName, output, nil)
				if want := refEpisode.RelativePaths[key]; err != nil || got != want {
					t.Fatalf("renderName() = %q, %v; want %q", got, err, want)
				}
			})
		}
	}
	for key, template := range seriesTemplates.Season {
		checkNamingKeys(t, seriesTemplates.Episodes, refs.Season[key])
		for kind, want := range refs.Season[key] {
			t.Run("season/"+key+"/"+kind, func(t *testing.T) {
				e := refs.Episodes[kind]
				n := profiles.Naming{Season: template, Standard: "{Original Title}", Daily: "{Original Title}", Anime: "{Original Title}"}
				got, err := renderName(n, e.match(t, library.SeriesType(kind)), "", e.Release.SourceFileName, output, nil)
				if err != nil || filepath.Dir(got) != want {
					t.Fatalf("renderName() = %q, %v; want directory %q", got, err, want)
				}
			})
		}
	}
}

type namingReference struct {
	Media struct{ Output namingReferenceMedia }
	Movie struct {
		Catalog   namingReferenceCatalog
		Release   namingReferenceRelease
		FileNames map[string]string
	}
	Episodes map[string]namingReferenceEpisode
	Season   map[string]map[string]string
}

type namingReferenceCatalog struct {
	Title          string
	Path           string
	Year           *int32
	IMDbID         *string
	TMDBID, TVDBID int32
	SeasonFolder   bool
}

func (c namingReferenceCatalog) title() library.Title {
	return library.Title{Title: c.Title, Path: c.Path, Year: c.Year, IMDbID: c.IMDbID, TMDBID: c.TMDBID}
}

type namingReferenceRelease struct {
	SourceFileName, Quality, ReleaseGroup, Edition string
	Revision                                       int
	CustomFormats                                  []struct {
		Name            string
		IncludeInRename bool
	}
}

func (r namingReferenceRelease) quality() parser.Quality {
	return parser.Quality{Name: r.Quality, Version: r.Revision}
}

type namingReferenceEpisode struct {
	Catalog namingReferenceCatalog
	Release namingReferenceRelease
	Episode struct {
		Title, AirDate              string
		SeasonNumber, EpisodeNumber int32
		AbsoluteEpisodeNumber       *int32
	}
	RelativePaths map[string]string
}

func (r namingReferenceEpisode) match(t *testing.T, kind library.SeriesType) fileMatch {
	t.Helper()
	aired, err := time.Parse(time.DateOnly, r.Episode.AirDate)
	if err != nil {
		t.Fatal(err)
	}
	return fileMatch{
		Series: &grabbing.CatalogSeries{Series: library.Series{
			Title: r.Catalog.title(), TVDBID: r.Catalog.TVDBID, SeriesType: kind, SeasonFolder: r.Catalog.SeasonFolder,
		}},
		Episode: &grabbing.CoveredEpisode{
			SeasonNumber: r.Episode.SeasonNumber,
			Episode: library.Episode{
				Title: r.Episode.Title, Number: r.Episode.EpisodeNumber, AbsoluteNumber: r.Episode.AbsoluteEpisodeNumber, AiredAt: &aired,
			},
		},
		Parsed: grabbing.ParsedRelease{Kind: library.MediaSeries, Episode: &parser.Episode{
			Quality: r.Release.quality(), ReleaseGroup: r.Release.ReleaseGroup,
		}},
	}
}

type namingReferenceMedia struct {
	Container, AudioCodec, VideoCodec string
	AudioChannels                     float64
	AudioLanguages                    []string
	VideoBitDepth, Width, Height      int
	Is3D                              bool
}

func (m namingReferenceMedia) snapshot(t *testing.T) ffprobe.Snapshot {
	t.Helper()
	if m.Container != "mp4" || m.VideoCodec != "H.264" || m.AudioCodec != "AAC" || len(m.AudioLanguages) != 1 {
		t.Fatalf("unsupported reference media: %+v", m)
	}
	base, lfe := math.Modf(m.AudioChannels)
	return ffprobe.Snapshot{Container: "mov,mp4,m4a,3gp,3g2,mj2", Tracks: []ffprobe.Track{
		{Kind: "video", Codec: "h264", BitDepth: m.VideoBitDepth, Width: m.Width, Height: m.Height, Stereo3D: m.Is3D},
		{
			Index: 1, Kind: "audio", Codec: "aac", Language: m.AudioLanguages[0],
			Channels: int(base) + int(math.Round(lfe*10)), ChannelLayout: "5.1",
		},
	}}
}

func loadNamingReference(t *testing.T) namingReference {
	t.Helper()
	file, err := os.Open("testdata/reference-names/names.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var refs namingReference
	if err := json.NewDecoder(file).Decode(&refs); err != nil {
		t.Fatal(err)
	}
	return refs
}

type namingGuide struct {
	File     map[string]string
	Season   map[string]string
	Episodes map[string]map[string]string
}

func loadNamingGuide(t *testing.T) (movie, series namingGuide) {
	t.Helper()
	file, err := os.Open("../../../cmd/armadarr/testdata/trash-guide.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	archive := tar.NewReader(gz)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		var target *namingGuide
		switch header.Name {
		case "Guides-master/docs/json/radarr/naming/radarr-naming.json":
			target = &movie
		case "Guides-master/docs/json/sonarr/naming/sonarr-naming.json":
			target = &series
		default:
			continue
		}
		if err := json.NewDecoder(archive).Decode(target); err != nil {
			t.Fatal(err)
		}
	}
	if len(movie.File) == 0 || len(series.Episodes) == 0 || len(series.Season) == 0 {
		t.Fatal("missing pinned naming templates")
	}
	return movie, series
}

func checkNamingKeys[A, B any](t *testing.T, guide map[string]A, expected map[string]B) {
	t.Helper()
	if len(guide) != len(expected) {
		t.Fatalf("%d guide entries, %d reference entries", len(guide), len(expected))
	}
	for key := range guide {
		if _, ok := expected[key]; !ok {
			t.Errorf("missing reference for %q", key)
		}
	}
}

func TestRenderNameRequiresOnlyTheSelectedSlots(t *testing.T) {
	refs := loadNamingReference(t)
	_, seriesTemplates := loadNamingGuide(t)
	output := refs.Media.Output.snapshot(t)
	for kind, refEpisode := range refs.Episodes {
		t.Run(kind, func(t *testing.T) {
			show := refEpisode.match(t, library.SeriesType(kind))
			selected := profiles.Naming{
				Movie: "{Original Title}", Season: seriesTemplates.Season["default"],
				Standard: "{Original Title}", Daily: "{Original Title}", Anime: "{Original Title}",
			}
			var slot *string
			switch kind {
			case "standard":
				slot = &selected.Standard
			case "daily":
				slot = &selected.Daily
			case "anime":
				slot = &selected.Anime
			default:
				t.Fatalf("unexpected series type %q", kind)
			}
			*slot = ""
			if got, err := renderName(selected, show, "", refEpisode.Release.SourceFileName, ffprobe.Snapshot{}, nil); err == nil || got != "" {
				t.Fatalf("missing series slot: got %q, %v", got, err)
			}
			*slot, selected.Season = seriesTemplates.Episodes[kind]["default"], ""
			if got, err := renderName(selected, show, "", refEpisode.Release.SourceFileName, output, nil); err == nil || got != "" {
				t.Fatalf("missing enabled season slot: got %q, %v", got, err)
			}
			show.Series.SeasonFolder = false
			got, err := renderName(selected, show, "", refEpisode.Release.SourceFileName, output, nil)
			if want := filepath.Base(refEpisode.RelativePaths["default"]); err != nil || got != want {
				t.Fatalf("without season folders: got %q, %v; want %q", got, err, want)
			}
		})
	}
	movie := fileMatch{Movie: &grabbing.CatalogMovie{}}
	if got, err := renderName(profiles.Naming{Standard: "{Original Title}"}, movie, "", refs.Movie.Release.SourceFileName, ffprobe.Snapshot{}, nil); err == nil || got != "" {
		t.Fatalf("missing movie slot: got %q, %v", got, err)
	}
}

func TestRenderNameRejectsUnsafeComponentsAndAmbiguousTargets(t *testing.T) {
	movie := fileMatch{Movie: &grabbing.CatalogMovie{Movie: library.Movie{Title: library.Title{Title: "Feature"}}}}
	for _, template := range []string{"../{Movie CleanTitle}", `/absolute`, `C:\absolute`, `.hidden`, "{Original Title}", "{Unrecognized}", "[{Movie CleanTitle", "\x00{Movie CleanTitle}"} {
		t.Run(template, func(t *testing.T) {
			if got, err := renderName(profiles.Naming{Movie: template}, movie, "", "", ffprobe.Snapshot{}, nil); err == nil || got != "" {
				t.Fatalf("renderName() = %q, %v; want no path and an error", got, err)
			}
		})
	}
	for _, source := range []string{"part/Feature.mkv", `part\Feature.mkv`, "\xff.mkv"} {
		if got, err := renderName(profiles.Naming{Movie: "{Original Title}"}, movie, "", source, ffprobe.Snapshot{}, nil); err == nil || got != "" {
			t.Errorf("invalid source basename %q: got %q, %v", source, got, err)
		}
	}
	for _, ambiguous := range []fileMatch{
		{Movie: movie.Movie, Series: &grabbing.CatalogSeries{}, Episode: &grabbing.CoveredEpisode{}},
		{Movie: movie.Movie, Parsed: grabbing.ParsedRelease{Kind: library.MediaSeries}},
	} {
		if got, err := renderName(profiles.Naming{Movie: "{Movie CleanTitle}"}, ambiguous, "", "Feature.mkv", ffprobe.Snapshot{}, nil); err == nil || got != "" {
			t.Errorf("ambiguous match %+v: got %q, %v", ambiguous, got, err)
		}
	}
	show := loadNamingReference(t).Episodes["standard"].match(t, library.SeriesStandard)
	if got, err := renderName(profiles.Naming{Season: "../Season {season:00}", Standard: "{Original Title}"}, show, "", "Episode.mkv", ffprobe.Snapshot{}, nil); err == nil || got != "" {
		t.Errorf("traversing season slot: got %q, %v", got, err)
	}
}

func TestRenderNameTruncatesEpisodeTitleOnAUTF8Boundary(t *testing.T) {
	show := loadNamingReference(t).Episodes["standard"].match(t, library.SeriesStandard)
	show.Series.SeasonFolder = false
	show.Episode.Title = strings.Repeat("é", 100)
	for _, tc := range []struct {
		name, seriesTitle string
		limit             int
	}{
		{name: "token limit", seriesTitle: "Series", limit: len("Series ") + 90 + len(".mp4")},
		{name: "component limit", seriesTitle: strings.Repeat("S", 162), limit: 255},
	} {
		t.Run(tc.name, func(t *testing.T) {
			show.Series.Title.Title = tc.seriesTitle
			n := profiles.Naming{Standard: "{Series CleanTitleWithoutYear} {Episode CleanTitle:90}"}
			got, err := renderName(n, show, "", "Episode.mkv", ffprobe.Snapshot{}, nil)
			if err != nil || !utf8.ValidString(got) || len(got) > tc.limit || !strings.HasPrefix(got, tc.seriesTitle+" é") || !strings.HasSuffix(got, "....mp4") {
				t.Fatalf("renderName() = %q, %v; want an ellipsis and a valid filename of at most %d bytes", got, err, tc.limit)
			}
		})
	}
}

func TestRenderNameOriginalTitleSmartColon(t *testing.T) {
	// Sonarr ReplaceCharacterFixture: smart colon with a following space uses " - ".
	movie := fileMatch{Movie: &grabbing.CatalogMovie{}}
	got, err := renderName(profiles.Naming{Movie: "{Original Title}"}, movie, "CSI: Crime Scene Investigation", "unrelated.mkv", ffprobe.Snapshot{}, nil)
	if want := "CSI - Crime Scene Investigation.mp4"; err != nil || got != want {
		t.Fatalf("renderName() = %q, %v; want %q", got, err, want)
	}
}

func TestRenderNameAudioLanguageOrder(t *testing.T) {
	// Sonarr FileNameBuilderFixture: English then German renders [EN+DE].
	show := loadNamingReference(t).Episodes["standard"].match(t, library.SeriesStandard)
	show.Series.SeasonFolder = false
	output := ffprobe.Snapshot{Tracks: []ffprobe.Track{
		{Kind: "audio", Language: "eng"},
		{Index: 1, Kind: "audio", Language: "ger"},
		{Index: 2, Kind: "audio", Language: "deu"},
		{Index: 3, Kind: "subtitle", Language: "spa"},
	}}
	got, err := renderName(profiles.Naming{Standard: "{MediaInfo AudioLanguages}"}, show, "", "Episode.mkv", output, nil)
	if want := "[EN+DE].mp4"; err != nil || got != want {
		t.Fatalf("renderName() = %q, %v; want %q", got, err, want)
	}
}
