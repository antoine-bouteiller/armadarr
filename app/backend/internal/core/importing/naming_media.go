package importing

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func addNamingMediaInfo(values map[string]string, snapshot ffprobe.Snapshot) {
	for _, token := range []string{"3d", "audiocodec", "audiochannels", "audiolanguages", "videocodec", "videobitdepth", "videodynamicrangetype"} {
		values["mediainfo "+token] = ""
	}
	var video, audio *ffprobe.Track
	var languages []string
	for i := range snapshot.Tracks {
		track := &snapshot.Tracks[i]
		switch track.Kind {
		case "video":
			if video == nil || (namingCoverArt(video.Codec) && !namingCoverArt(track.Codec)) {
				video = track
			}
		case "audio":
			if audio == nil {
				audio = track
			}
			if code := strings.ToUpper(library.NormalizeLanguage(strings.TrimSpace(track.Language))); code != "" && !slices.Contains(languages, code) {
				languages = append(languages, code)
			}
		}
	}
	if audio != nil {
		values["mediainfo audiocodec"] = namingAudioCodec(*audio)
		values["mediainfo audiochannels"] = namingAudioChannels(*audio)
	}
	if len(languages) > 0 && (len(languages) != 1 || languages[0] != "EN") {
		values["mediainfo audiolanguages"] = "[" + strings.Join(languages, "+") + "]"
	}
	if video != nil {
		values["mediainfo videocodec"] = namingVideoCodec(video.Codec)
		depth := video.BitDepth
		if depth <= 0 {
			depth = 8
		}
		values["mediainfo videobitdepth"] = strconv.Itoa(depth)
		values["mediainfo videodynamicrangetype"] = namingDynamicRange(*video)
		if video.Stereo3D {
			values["mediainfo 3d"] = "3D"
		}
	}
}

func namingCoverArt(codec string) bool { return codec == "mjpeg" || codec == "png" }

var namingChannelPosition = regexp.MustCompile(`^\d\.\d`)

func namingAudioChannels(audio ffprobe.Track) string {
	if position := namingChannelPosition.FindString(audio.ChannelLayout); position != "" {
		return position
	}
	if audio.Channels > 0 {
		return fmt.Sprintf("%d.0", audio.Channels)
	}
	return ""
}

func namingAudioCodec(audio ffprobe.Track) string {
	switch audio.Codec {
	case "aac", "ac3", "eac3", "flac", "mp2", "mp3":
		return strings.ToUpper(audio.Codec)
	case "truehd":
		return "TrueHD"
	case "dts":
		switch audio.Profile {
		case "DTS:X":
			return "DTS-X"
		case "DTS-HD MA", "DTS-ES", "DTS-HD HRA", "DTS Express", "DTS 96/24":
			return audio.Profile
		default:
			return "DTS"
		}
	case "opus":
		return "Opus"
	case "vorbis":
		return "Vorbis"
	case "wmav1", "wmav2", "wmapro":
		return "WMA"
	}
	if strings.HasPrefix(audio.Codec, "pcm_") || strings.HasPrefix(audio.Codec, "adpcm_") {
		return "PCM"
	}
	return audio.Codec
}

func namingVideoCodec(codec string) string {
	switch codec {
	case "h264":
		// The captured imports label their AVC stream x264. Snapshot has the codec,
		// not the encoder tag used to distinguish alternative labels for AVC.
		return "x264"
	case "hevc":
		return "h265"
	case "mpeg2video":
		return "MPEG2"
	case "mpeg1video":
		return "MPEG"
	case "vc1", "av1", "vp7", "vp8", "vp9":
		return strings.ToUpper(codec)
	case "wmv1", "wmv2", "wmv3":
		return "WMV"
	case "mpeg4", "msmpeg4v1", "msmpeg4v2", "msmpeg4v3", "qtrle", "rpza", "rv10", "rv20", "rv30", "rv40", "cinepak", "rawvideo", "msvideo1":
		return ""
	}
	if strings.Contains(codec, "vp6") {
		return "VP6"
	}
	return strings.TrimSpace(codec)
}

func namingDynamicRange(video ffprobe.Track) string {
	if video.BitDepth < 10 {
		return ""
	}
	if video.DolbyVisionProfile > 0 {
		// Profile and transfer alone don't expose every DV base-layer compatibility ID.
		switch {
		case video.DolbyVisionProfile == 5:
			return "DV"
		case video.HDR10Plus:
			return "DV HDR10Plus"
		case video.ColorTransfer == "arib-std-b67":
			return "DV HLG"
		case video.ColorTransfer == "smpte2084" && video.ColorPrimaries == "bt2020":
			return "DV HDR10"
		default:
			return "DV"
		}
	}
	if video.ColorPrimaries == "bt2020" {
		switch video.ColorTransfer {
		case "arib-std-b67":
			return "HLG"
		case "smpte2084":
			if video.HDR10Plus {
				return "HDR10Plus"
			}
			// Snapshot doesn't record the mastering or light-level metadata needed for HDR10.
			return "PQ"
		}
	}
	return ""
}
