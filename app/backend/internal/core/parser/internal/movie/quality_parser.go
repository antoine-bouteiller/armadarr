package movie

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

func parseQuality(s *rx.Session, name string) QualityModel {
	name = strings.TrimSpace(name)
	if name == "" {
		return QualityModel{Quality: qualityUnknown, Revision: Revision{Version: 1}}
	}
	result := parseQualityName(s, name)
	if !result.invalidRevision && result.Quality.ID == qualityUnknown.ID && !containsInvalidPathChars(name) {
		result.Quality = qualityForExtension(filepath.Ext(name))
		result.sourceDetection = detectionExtension
		result.resolutionDetection = detectionExtension
		result.modifierDetection = detectionExtension
	}
	return result
}

func containsInvalidPathChars(name string) bool {
	if runtime.GOOS == "windows" {
		for _, c := range name {
			if c < 32 || strings.ContainsRune(`"<>|`, c) {
				return true
			}
		}
		return false
	}
	return strings.ContainsRune(name, 0)
}

func parseQualityName(s *rx.Session, name string) QualityModel {
	normalizedName := strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
	result := parseQualityModifiers(s, name, normalizedName)
	if !result.invalidRevision {
		result.Quality = qualityFromName(s, name, normalizedName, &result)
	}
	return result
}

func qualityFromName(session *rx.Session, name, normalizedName string, result *QualityModel) Quality {
	lowerName := strings.ToLower(normalizedName)
	sourceMatch := lastMatch(session.Matches(sourceRegex, normalizedName))
	resolution := parseResolution(session, normalizedName)
	codecMatch := session.Match(codecRegex, normalizedName)
	remuxMatch := session.IsMatch(remuxRegex, normalizedName) || session.IsMatch(germanRemuxRegex, normalizedName)
	brDiskMatch := session.IsMatch(brDiskRegex, normalizedName)

	if session.IsMatch(rawHDRegex, normalizedName) && !brDiskMatch {
		result.sourceDetection = detectionName
		result.resolutionDetection = detectionName
		return qualityRAWHD
	}

	if resolution != 0 {
		result.resolutionDetection = detectionName
	}

	if sourceMatch != nil {
		result.sourceDetection = detectionName

		if hasGroup(sourceMatch, "bluray") {
			if brDiskMatch {
				return qualityBRDISK
			}

			if hasGroup(codecMatch, "xvid") || hasGroup(codecMatch, "divx") {
				return qualityBluray480p
			}

			if resolution == 2160 {
				return remuxQuality(remuxMatch, qualityRemux2160p, qualityBluray2160p)
			}

			if resolution == 1080 {
				return remuxQuality(remuxMatch, qualityRemux1080p, qualityBluray1080p)
			}

			if resolution == 720 {
				return qualityBluray720p
			}

			if resolution == 576 {
				return qualityBluray576p
			}

			if resolution == 360 || resolution == 480 ||
				resolution == 540 {
				return qualityBluray480p
			}

			// Treat a remux without a source as 1080p, not 720p.
			// 720p remux should fallback as 720p BluRay
			if remuxMatch && resolution != 720 {
				return qualityRemux1080p
			}

			return qualityBluray720p
		}

		if hasGroup(sourceMatch, "webdl") {
			if resolution == 2160 {
				return qualityWEBDL2160p
			}

			if resolution == 1080 {
				return qualityWEBDL1080p
			}

			if resolution == 720 {
				return qualityWEBDL720p
			}

			if strings.Contains(name, "[WEBDL]") {
				return qualityWEBDL720p
			}

			return qualityWEBDL480p
		}

		if hasGroup(sourceMatch, "webrip") {
			if resolution == 2160 {
				return qualityWEBRip2160p
			}

			if resolution == 1080 {
				return qualityWEBRip1080p
			}

			if resolution == 720 {
				return qualityWEBRip720p
			}

			return qualityWEBRip480p
		}

		if hasGroup(sourceMatch, "scr") {
			return qualityDVDSCR
		}

		if hasGroup(sourceMatch, "cam") {
			return qualityCAM
		}

		if hasGroup(sourceMatch, "ts") {
			q := qualityTELESYNC
			q.Resolution = resolution
			return q
		}

		if hasGroup(sourceMatch, "tc") {
			return qualityTELECINE
		}

		if hasGroup(sourceMatch, "wp") {
			return qualityWORKPRINT
		}

		if hasGroup(sourceMatch, "regional") {
			return qualityREGIONAL
		}

		if hasGroup(sourceMatch, "hdtv") {
			if session.IsMatch(mpeg2Regex, normalizedName) {
				return qualityRAWHD
			}

			if resolution == 2160 {
				return qualityHDTV2160p
			}

			if resolution == 1080 {
				return qualityHDTV1080p
			}

			if resolution == 720 {
				return qualityHDTV720p
			}

			if strings.Contains(name, "[HDTV]") {
				return qualityHDTV720p
			}

			return qualitySDTV
		}

		if hasGroup(sourceMatch, "bdrip") ||
			hasGroup(sourceMatch, "brrip") {
			switch resolution {
			case 720:
				return qualityBluray720p
			case 1080:
				return qualityBluray1080p
			case 2160:
				return qualityBluray2160p
			case 576:
				return qualityBluray576p
			default:
				return qualityBluray480p
			}
		}

		if hasGroup(sourceMatch, "dvdr") {
			return qualityDVDR
		}

		if hasGroup(sourceMatch, "dvd") {
			return qualityDVD
		}

		if hasGroup(sourceMatch, "pdtv") ||
			hasGroup(sourceMatch, "sdtv") ||
			hasGroup(sourceMatch, "dsr") ||
			hasGroup(sourceMatch, "tvrip") {
			if resolution == 1080 || strings.Contains(lowerName, "1080p") {
				return qualityHDTV1080p
			}

			if resolution == 720 || strings.Contains(lowerName, "720p") {
				return qualityHDTV720p
			}

			if session.IsMatch(highDefPdtvRegex, normalizedName) {
				result.resolutionDetection = detectionName
				return qualityHDTV720p
			}

			return qualitySDTV
		}
	}

	if sourceMatch == nil && remuxMatch && resolution != 0 {
		result.sourceDetection = detectionUnknown

		if resolution == 480 {
			return qualityBluray480p
		}

		if resolution == 720 {
			return qualityBluray720p
		}

		if resolution == 2160 {
			return qualityRemux2160p
		}

		if resolution == 1080 {
			return qualityRemux1080p
		}
	}

	// Anime Bluray matching
	if session.IsMatch(animeBlurayRegex, normalizedName) {
		result.sourceDetection = detectionName

		if resolution == 360 || resolution == 480 ||
			resolution == 540 || resolution == 576 ||
			strings.Contains(lowerName, "480p") {
			result.resolutionDetection = detectionName
			return qualityDVD
		}

		if resolution == 1080 || strings.Contains(lowerName, "1080p") {
			result.resolutionDetection = detectionName
			return remuxQuality(remuxMatch, qualityRemux1080p, qualityBluray1080p)
		}

		if resolution == 2160 || strings.Contains(lowerName, "2160p") {
			result.resolutionDetection = detectionName
			return remuxQuality(remuxMatch, qualityRemux2160p, qualityBluray2160p)
		}

		// Treat a remux without a source as 1080p, not 720p.
		// 720p remux should fallback as 720p BluRay
		if remuxMatch && resolution != 720 {
			return qualityRemux1080p
		}

		return qualityBluray720p
	}

	if session.IsMatch(animeWebDlRegex, normalizedName) {
		result.sourceDetection = detectionName

		if resolution == 360 || resolution == 480 ||
			resolution == 540 || resolution == 576 ||
			strings.Contains(lowerName, "480p") {
			result.resolutionDetection = detectionName
			return qualityWEBDL480p
		}

		if resolution == 1080 || strings.Contains(lowerName, "1080p") {
			result.resolutionDetection = detectionName
			return qualityWEBDL1080p
		}

		if resolution == 2160 || strings.Contains(lowerName, "2160p") {
			result.resolutionDetection = detectionName
			return qualityWEBDL2160p
		}

		return qualityWEBDL720p
	}

	if resolution != 0 {
		source := sourceUnknown
		modifier := modifierNone

		if remuxMatch {
			result.sourceDetection = detectionName
			source = sourceBluray
			modifier = modifierRemux
		} else {
			q := qualityForExtension(pathExtension(name))

			if q.ID != qualityUnknown.ID {
				result.sourceDetection = detectionExtension
				source = q.Source
			}
		}

		if resolution == 2160 {
			result.resolutionDetection = detectionName

			if source == sourceUnknown {
				return qualityHDTV2160p
			}
			return findQuality(source, 2160, modifier)
		}

		if resolution == 1080 {
			result.resolutionDetection = detectionName

			if source == sourceUnknown {
				return qualityHDTV1080p
			}
			return findQuality(source, 1080, modifier)
		}

		if resolution == 720 {
			result.resolutionDetection = detectionName

			if source == sourceUnknown {
				return qualityHDTV720p
			}
			return findQuality(source, 720, modifier)
		}

		if resolution == 360 || resolution == 480 ||
			resolution == 540 || resolution == 576 {
			result.resolutionDetection = detectionName

			if source == sourceUnknown {
				return qualitySDTV
			}
			return findQuality(source, 480, modifier)
		}
	}

	if hasGroup(codecMatch, "x264") {
		return qualitySDTV
	}

	if strings.Contains(lowerName, "848x480") {
		result.resolutionDetection = detectionName

		if strings.Contains(normalizedName, "dvd") {
			result.sourceDetection = detectionName
			return qualityDVD
		}
		if strings.Contains(lowerName, "bluray") {
			result.sourceDetection = detectionName
			return qualityBluray480p
		}
		return qualitySDTV
	}

	if strings.Contains(lowerName, "1280x720") {
		result.resolutionDetection = detectionName

		if strings.Contains(lowerName, "bluray") {
			result.sourceDetection = detectionName
			return qualityBluray720p
		}
		return qualityHDTV720p
	}

	if strings.Contains(lowerName, "1920x1080") {
		result.resolutionDetection = detectionName

		if strings.Contains(lowerName, "bluray") {
			result.sourceDetection = detectionName
			return qualityBluray1080p
		}
		return qualityHDTV1080p
	}

	if strings.Contains(lowerName, "bluray720p") {
		result.sourceDetection = detectionName
		result.resolutionDetection = detectionName
		return qualityBluray720p
	}

	if strings.Contains(lowerName, "bluray1080p") {
		result.sourceDetection = detectionName
		result.resolutionDetection = detectionName
		return qualityBluray1080p
	}

	if strings.Contains(lowerName, "bluray2160p") {
		result.sourceDetection = detectionName
		result.resolutionDetection = detectionName
		return qualityBluray2160p
	}

	if q := otherSourceMatch(session, normalizedName); q.ID != qualityUnknown.ID {
		result.sourceDetection = detectionName
		return q
	}

	return qualityUnknown
}

func parseResolution(s *rx.Session, name string) int {
	match := s.Match(resolutionRegex, name)
	alt := s.Match(alternativeResolutionRegex, name)
	switch {
	case hasGroup(match, "R360p"):
		return 360
	case hasGroup(match, "R480p"):
		return 480
	case hasGroup(match, "R540p"):
		return 540
	case hasGroup(match, "R576p"):
		return 576
	case hasGroup(match, "R720p"):
		return 720
	case hasGroup(match, "R1080p"):
		return 1080
	case hasGroup(match, "R2160p") || hasGroup(alt, "R2160p"):
		return 2160
	default:
		return 0
	}
}

func otherSourceMatch(s *rx.Session, name string) Quality {
	m := s.Match(otherSourceRegex, name)
	switch {
	case hasGroup(m, "sdtv"):
		return qualitySDTV
	case hasGroup(m, "hdtv"):
		return qualityHDTV720p
	default:
		return qualityUnknown
	}
}

func parseQualityModifiers(session *rx.Session, name, normalizedName string) QualityModel {
	result := QualityModel{Quality: qualityUnknown, Revision: Revision{Version: 1}}
	m := session.Match(versionRegex, normalizedName)
	version := 1
	if m != nil {
		var ok bool
		version, ok = parseInt(rx.Group(m, "version"))
		if !ok {
			result.invalidRevision = true
			return result
		}
		result.Revision.Version = version
		result.revisionDetection = detectionName
	}
	if session.IsMatch(properRegex, normalizedName) {
		result.Revision.Version = version + 1
		result.revisionDetection = detectionName
	}
	if session.IsMatch(repackRegex, normalizedName) {
		result.Revision.Version = version + 1
		result.Revision.IsRepack = true
		result.revisionDetection = detectionName
	}
	if n := len(session.Matches(realRegex, name)); n > 0 {
		result.Revision.Real = n
		result.revisionDetection = detectionName
	}
	return result
}

func remuxQuality(remux bool, yes, no Quality) Quality {
	if remux {
		return yes
	}
	return no
}

func findQuality(source, resolution, modifier int) Quality {
	fallback := qualityUnknown
	for _, quality := range allQualities {
		if quality.Modifier != modifier || quality.ID == qualityUnknown.ID {
			continue
		}
		if quality.Resolution == resolution && quality.Source == source {
			return quality
		}
		if quality.Resolution == resolution && quality.Source >= source && (fallback.ID == qualityUnknown.ID || quality.Source < fallback.Source) {
			fallback = quality
		}
	}
	for _, q := range allQualities {
		if q.Source == source && q.Resolution == 0 && q.Modifier == modifier && q.ID != qualityUnknown.ID {
			return q
		}
	}
	return fallback
}
