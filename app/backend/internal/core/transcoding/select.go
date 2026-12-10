package transcoding

import (
	"errors"
	"slices"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffmpeg"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

const mp4Container = "mov,mp4,m4a,3gp,3g2,mj2"

type (
	// AudioMap is the output codec and tag for one selected input stream.
	AudioMap = ffmpeg.AudioMap
	// SubtitleMap selects a text stream for extraction.
	SubtitleMap struct {
		Input                   int
		Language                string
		Forced, HearingImpaired bool
	}
	// StreamPlan lists streams in output order, referencing absolute input indices.
	StreamPlan struct {
		Rewrite   bool
		Video     []int
		Audio     []AudioMap
		Subtitles []SubtitleMap
	}
)

// Select decides from the probe snapshot; input indices are absolute, never slice positions.
func Select(ext string, snapshot ffprobe.Snapshot, original string, languages library.Languages) (StreamPlan, error) {
	original = trackLanguage(original)
	native, foreign := library.NormalizeLanguage(languages.Native), library.NormalizeLanguage(languages.Foreign)
	plan := StreamPlan{Rewrite: !strings.EqualFold(ext, ".mp4") || snapshot.Container != mp4Container}
	var audio, subs []ffprobe.Track
	var audioCount int
	for _, track := range snapshot.Tracks {
		switch track.Kind {
		case "video":
			switch track.Codec {
			case "mjpeg", "png", "gif":
				plan.Rewrite = true
			default:
				plan.Video = append(plan.Video, track.Index)
			}
		case "audio":
			audioCount++
			if !strings.Contains(strings.ToLower(track.Title), "commentary") {
				audio = append(audio, track)
			}
		case "subtitle":
			switch track.Codec {
			case "subrip", "ass", "mov_text":
				subs = append(subs, track)
			}
		}
	}
	if len(plan.Video) == 0 {
		return StreamPlan{}, errors.New("no eligible video")
	}
	for _, lang := range distinct(original, native, foreign) {
		if track, ok := bestTrack(audio, func(candidate ffprobe.Track) int {
			label := trackLanguage(candidate.Language)
			rank := 1
			if label != lang {
				if label != "und" || lang != original {
					return 0
				}
				rank++
			}
			if !compatible(candidate.Codec) {
				rank += 2
			}
			return rank
		}); ok {
			tag := library.BibliographicLanguage(lang)
			codec := "copy"
			if !compatible(track.Codec) {
				codec = "aac"
			}
			plan.Audio = append(plan.Audio, AudioMap{Input: track.Index, Codec: codec, Language: tag})
			plan.Rewrite = plan.Rewrite || codec != "copy" || track.Language != tag
		}
	}
	if len(plan.Audio) == 0 {
		return StreamPlan{}, errors.New("no eligible audio")
	}
	for _, lang := range distinct(foreign, native) {
		if original == native && lang != native {
			continue
		}
		if track, ok := bestTrack(subs, func(candidate ffprobe.Track) int {
			label := trackLanguage(candidate.Language)
			forced, sdh := subtitleFlags(candidate)
			if original == native {
				if label == native && forced {
					return 1
				}
				return 0
			}
			if forced {
				return 0
			}
			rank := 1
			if label != lang {
				if label != "und" || lang != foreign {
					return 0
				}
				rank += 2
			}
			if sdh {
				rank++
			}
			return rank
		}); ok {
			forced, sdh := subtitleFlags(track)
			plan.Subtitles = append(plan.Subtitles, SubtitleMap{track.Index, lang, forced, sdh})
		}
	}
	plan.Rewrite = plan.Rewrite || len(plan.Subtitles) > 0 || len(plan.Audio) != audioCount
	return plan, nil
}

func compatible(codec string) bool { return codec == "aac" || codec == "ac3" || codec == "eac3" }

func distinct(languages ...string) []string {
	var out []string
	for _, lang := range languages {
		if lang != "" && !slices.Contains(out, lang) {
			out = append(out, lang)
		}
	}
	return out
}

func trackLanguage(tag string) string {
	if tag == "" || strings.EqualFold(tag, "und") {
		return "und"
	}
	return library.NormalizeLanguage(tag)
}

// Lower positive ranks win. On ties keep the first stream in input order.
func bestTrack(tracks []ffprobe.Track, rank func(ffprobe.Track) int) (ffprobe.Track, bool) {
	var best ffprobe.Track
	bestRank := 0
	for _, track := range tracks {
		if r := rank(track); r > 0 && (bestRank == 0 || r < bestRank) {
			bestRank, best = r, track
		}
	}
	return best, bestRank > 0
}

func subtitleFlags(track ffprobe.Track) (bool, bool) {
	title := strings.ToLower(track.Title)
	return track.Forced || strings.Contains(title, "forced"), track.HearingImpaired || strings.Contains(title, "sdh") || strings.Contains(title, "hearing impaired")
}
