package series

import (
	"path"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

// ParseQuality parses only the quality of a name as Sonarr's QualityParser.ParseQuality.
func ParseQuality(s *rx.Session, name string) QualityModel { return parseQuality(s, name) }

// ResolutionStated is false when the resolution is a default for the source or extension.
func (q QualityModel) ResolutionStated() bool { return q.resolutionDetection == detectionName }

func parseQuality(s *rx.Session, name string) QualityModel {
	name = strings.TrimSpace(name)
	if name == "" {
		return QualityModel{Quality: qualityUnknown, Revision: Revision{Version: 1}}
	}
	result := parseQualityName(s, name)
	if !result.invalidRevision && result.Quality == qualityUnknown && !strings.ContainsRune(name, 0) {
		result.Quality = qualityForExtension(path.Ext(name))
		result.sourceDetection = detectionExtension
		result.resolutionDetection = detectionExtension
	}
	return result
}

func parseQualityName(session *rx.Session, name string) QualityModel {
	normalized := strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
	result := parseQualityModifiers(session, name, normalized)
	if result.invalidRevision {
		return result
	}
	if session.IsMatch(rawHDRegex, normalized) {
		result.sourceDetection = detectionName
		result.resolutionDetection = detectionName
		result.Quality = qualityRAWHD
		return result
	}

	source := lastMatch(session.Matches(sourceRegex, normalized))
	resolution := parseResolution(session, normalized)
	codec := session.Match(codecRegex, normalized)
	remux := session.IsMatch(remuxRegex, normalized)
	if resolution != 0 {
		result.resolutionDetection = detectionName
	}
	lower := lowerInvariant(normalized)

	if source != nil {
		result.sourceDetection = detectionName
		switch {
		case groupFound(source, "bluray"):
			switch {
			case groupFound(codec, "xvid") || groupFound(codec, "divx"):
				result.Quality = qualityBluray480p
			case resolution == 2160 || resolution == 1080:
				result.Quality = blurayHD(resolution, remux)
			case resolution == 576:
				result.Quality = qualityBluray576p
			case resolution == 360 || resolution == 480 || resolution == 540:
				result.Quality = qualityBluray480p
			case remux && resolution != 720:
				result.Quality = qualityBluray1080pRemux
			default:
				result.Quality = qualityBluray720p
			}
			return result
		case groupFound(source, "webdl"):
			switch {
			case resolution == 2160:
				result.Quality = qualityWEBDL2160p
			case resolution == 1080:
				result.Quality = qualityWEBDL1080p
			case resolution == 720 || strings.Contains(name, "[WEBDL]"):
				result.Quality = qualityWEBDL720p
			default:
				result.Quality = qualityWEBDL480p
			}
			return result
		case groupFound(source, "webrip"):
			switch resolution {
			case 2160:
				result.Quality = qualityWEBRip2160p
			case 1080:
				result.Quality = qualityWEBRip1080p
			case 720:
				result.Quality = qualityWEBRip720p
			default:
				result.Quality = qualityWEBRip480p
			}
			return result
		case groupFound(source, "hdtv"):
			switch {
			case session.IsMatch(mpeg2Regex, normalized):
				result.Quality = qualityRAWHD
			case resolution == 2160:
				result.Quality = qualityHDTV2160p
			case resolution == 1080:
				result.Quality = qualityHDTV1080p
			case resolution == 720 || strings.Contains(name, "[HDTV]"):
				result.Quality = qualityHDTV720p
			default:
				result.Quality = qualitySDTV
			}
			return result
		case groupFound(source, "bdrip") || groupFound(source, "brrip"):
			switch resolution {
			case 720:
				result.Quality = qualityBluray720p
			case 1080, 2160:
				result.Quality = blurayHD(resolution, false)
			default:
				result.Quality = qualityBluray480p
			}
			return result
		case groupFound(source, "dvd"):
			result.Quality = qualityDVD
			return result
		case groupFound(source, "pdtv") || groupFound(source, "sdtv") || groupFound(source, "dsr") || groupFound(source, "tvrip"):
			switch {
			case resolution == 1080 || strings.Contains(lower, "1080p"):
				result.Quality = qualityHDTV1080p
			case resolution == 720 || strings.Contains(lower, "720p"):
				result.Quality = qualityHDTV720p
			case session.IsMatch(highDefPdtvRegex, normalized):
				result.resolutionDetection = detectionName
				result.Quality = qualityHDTV720p
			default:
				result.Quality = qualitySDTV
			}
			return result
		}
	}
	if source == nil && remux && resolution != 0 {
		result.sourceDetection = detectionUnknown
		switch resolution {
		case 480:
			result.Quality = qualityBluray480p
			return result
		case 720:
			result.Quality = qualityBluray720p
			return result
		case 2160, 1080:
			result.Quality = blurayHD(resolution, true)
			return result
		}
	}
	if session.IsMatch(animeBlurayRegex, normalized) {
		result.sourceDetection = detectionName
		switch {
		case resolution != 0 && resolution <= 576 || strings.Contains(lower, "480p"):
			result.resolutionDetection = detectionName
			result.Quality = qualityDVD
		case resolution == 1080 || strings.Contains(lower, "1080p"):
			result.resolutionDetection = detectionName
			result.Quality = blurayHD(1080, remux)
		case resolution == 2160 || strings.Contains(lower, "2160p"):
			result.resolutionDetection = detectionName
			result.Quality = blurayHD(2160, remux)
		case remux && resolution != 720:
			result.Quality = qualityBluray1080pRemux
		default:
			result.Quality = qualityBluray720p
		}
		return result
	}
	if session.IsMatch(animeWebDlRegex, normalized) {
		result.sourceDetection = detectionName
		switch {
		case resolution != 0 && resolution <= 576 || strings.Contains(lower, "480p"):
			result.resolutionDetection = detectionName
			result.Quality = qualityWEBDL480p
		case resolution == 1080 || strings.Contains(lower, "1080p"):
			result.resolutionDetection = detectionName
			result.Quality = qualityWEBDL1080p
		case resolution == 2160 || strings.Contains(lower, "2160p"):
			result.resolutionDetection = detectionName
			result.Quality = qualityWEBDL2160p
		default:
			result.Quality = qualityWEBDL720p
		}
		return result
	}
	if resolution != 0 {
		qualitySource := sourceUnknown
		if remux {
			result.sourceDetection = detectionName
			qualitySource = sourceBlurayRaw
		} else if dot := strings.LastIndexByte(name, '.'); dot != -1 {
			if q := qualityForExtension(name[dot:]); q != qualityUnknown {
				result.sourceDetection = detectionExtension
				qualitySource = q.Source
			}
		}
		if resolution < 720 {
			resolution = 480
		}
		if qualitySource == sourceUnknown {
			qualitySource = sourceTelevision
		}
		result.resolutionDetection = detectionName
		result.Quality = qualityForSource(qualitySource, resolution)
		return result
	}

	switch {
	case groupFound(codec, "x264"):
		result.Quality = qualitySDTV
	case strings.Contains(normalized, "848x480"):
		result.resolutionDetection = detectionName
		switch {
		case strings.Contains(normalized, "dvd"):
			result.sourceDetection = detectionName
			result.Quality = qualityDVD
		case strings.Contains(lower, "bluray"):
			result.sourceDetection = detectionName
			result.Quality = qualityBluray480p
		default:
			result.Quality = qualitySDTV
		}
	case strings.Contains(lower, "1280x720"):
		result.resolutionDetection = detectionName
		result.Quality = qualityHDTV720p
		if strings.Contains(lower, "bluray") {
			result.sourceDetection = detectionName
			result.Quality = qualityBluray720p
		}
	case strings.Contains(lower, "1920x1080"):
		result.resolutionDetection = detectionName
		result.Quality = qualityHDTV1080p
		if strings.Contains(lower, "bluray") {
			result.sourceDetection = detectionName
			result.Quality = qualityBluray1080p
		}
	case strings.Contains(lower, "bluray720p"):
		result.sourceDetection = detectionName
		result.resolutionDetection = detectionName
		result.Quality = qualityBluray720p
	case strings.Contains(lower, "bluray1080p"):
		result.sourceDetection = detectionName
		result.resolutionDetection = detectionName
		result.Quality = qualityBluray1080p
	case strings.Contains(lower, "bluray2160p"):
		result.sourceDetection = detectionName
		result.resolutionDetection = detectionName
		result.Quality = qualityBluray2160p
	default:
		match := session.Match(otherSourceRegex, normalized)
		switch {
		case groupFound(match, "sdtv"):
			result.sourceDetection = detectionName
			result.Quality = qualitySDTV
		case groupFound(match, "hdtv"):
			result.sourceDetection = detectionName
			result.Quality = qualityHDTV720p
		}
	}
	return result
}

func blurayHD(resolution int, remux bool) Quality {
	if resolution == 2160 {
		if remux {
			return qualityBluray2160pRemux
		}
		return qualityBluray2160p
	}
	if remux {
		return qualityBluray1080pRemux
	}
	return qualityBluray1080p
}

func qualityForExtension(extension string) Quality {
	if q, ok := mediaExtensions[lowerInvariant(extension)]; ok {
		return q
	}
	return qualityUnknown
}

func qualityForSource(source, resolution int) Quality {
	if resolution < 720 {
		switch source {
		case sourceTelevision:
			return qualitySDTV
		case sourceWeb:
			return qualityWEBDL480p
		case sourceWebRip:
			return qualityWEBRip480p
		}
	}
	nearest := qualityUnknown
	for _, q := range qualityOrder {
		if q.Resolution == resolution && q.Source >= source && (nearest == qualityUnknown || nearest.Source > q.Source) {
			nearest = q
		}
	}
	return nearest
}

func parseResolution(s *rx.Session, name string) int {
	match := s.Match(resolutionRegex, name)
	alternative := s.Match(alternativeResolutionRegex, name)
	for _, resolution := range []struct {
		group string
		value int
	}{
		{"R360p", 360},
		{"R480p", 480},
		{"R540p", 540},
		{"R576p", 576},
		{"R720p", 720},
		{"R1080p", 1080},
		{"R2160p", 2160},
	} {
		if groupFound(match, resolution.group) {
			return resolution.value
		}
	}
	if groupFound(alternative, "R2160p") {
		return 2160
	}
	return 0
}

func parseQualityModifiers(session *rx.Session, name, normalized string) QualityModel {
	result := QualityModel{Quality: qualityUnknown, Revision: Revision{Version: 1}}
	match := session.Match(versionRegex, normalized)
	version := 1
	if match != nil {
		var ok bool
		version, ok = parseInt(rx.Group(match, "version"))
		if !ok {
			result.invalidRevision = true
			return result
		}
		result.Revision.Version = version
		result.revisionDetection = detectionName
	}
	if session.IsMatch(properRegex, normalized) {
		result.Revision.Version = version + 1
		result.revisionDetection = detectionName
	}
	if session.IsMatch(repackRegex, normalized) {
		result.Revision.Version = version + 1
		result.Revision.IsRepack = true
		result.revisionDetection = detectionName
	}
	if count := len(session.Matches(realRegex, name)); count > 0 {
		result.Revision.Real = count
		result.revisionDetection = detectionName
	}
	return result
}
