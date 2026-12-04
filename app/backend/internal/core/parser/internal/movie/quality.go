package movie

// QualityModel is the inferred quality and revision of a movie release.
type QualityModel struct {
	Quality                                                                    Quality
	Revision                                                                   Revision
	invalidRevision                                                            bool
	sourceDetection, resolutionDetection, modifierDetection, revisionDetection detectionSource
}

// Quality identifies a Radarr quality and its source, resolution and modifier.
type Quality struct {
	ID         int
	Name       string
	Source     int
	Resolution int
	Modifier   int
}

// Revision records proper, repack and REAL tags.
type Revision struct {
	Version  int
	Real     int
	IsRepack bool
}

type detectionSource int

const (
	detectionUnknown detectionSource = iota
	detectionName
	detectionExtension
)

const (
	sourceUnknown = iota
	sourceCam
	sourceTelesync
	sourceTelecine
	sourceWorkprint
	sourceDvd
	sourceTv
	sourceWebdl
	sourceWebrip
	sourceBluray
)

const (
	modifierNone = iota
	modifierRegional
	modifierScreener
	modifierRawhd
	modifierBrdisk
	modifierRemux
)

var (
	qualityUnknown     = Quality{0, "Unknown", sourceUnknown, 0, modifierNone}
	qualityWORKPRINT   = Quality{24, "WORKPRINT", sourceWorkprint, 0, modifierNone}
	qualityCAM         = Quality{25, "CAM", sourceCam, 0, modifierNone}
	qualityTELESYNC    = Quality{26, "TELESYNC", sourceTelesync, 0, modifierNone}
	qualityTELECINE    = Quality{27, "TELECINE", sourceTelecine, 0, modifierNone}
	qualityDVDSCR      = Quality{28, "DVDSCR", sourceDvd, 480, modifierScreener}
	qualityREGIONAL    = Quality{29, "REGIONAL", sourceDvd, 480, modifierRegional}
	qualitySDTV        = Quality{1, "SDTV", sourceTv, 480, modifierNone}
	qualityDVD         = Quality{2, "DVD", sourceDvd, 0, modifierNone}
	qualityDVDR        = Quality{23, "DVD-R", sourceDvd, 480, modifierRemux}
	qualityHDTV720p    = Quality{4, "HDTV-720p", sourceTv, 720, modifierNone}
	qualityHDTV1080p   = Quality{9, "HDTV-1080p", sourceTv, 1080, modifierNone}
	qualityHDTV2160p   = Quality{16, "HDTV-2160p", sourceTv, 2160, modifierNone}
	qualityWEBDL480p   = Quality{8, "WEBDL-480p", sourceWebdl, 480, modifierNone}
	qualityWEBDL720p   = Quality{5, "WEBDL-720p", sourceWebdl, 720, modifierNone}
	qualityWEBDL1080p  = Quality{3, "WEBDL-1080p", sourceWebdl, 1080, modifierNone}
	qualityWEBDL2160p  = Quality{18, "WEBDL-2160p", sourceWebdl, 2160, modifierNone}
	qualityBluray480p  = Quality{20, "Bluray-480p", sourceBluray, 480, modifierNone}
	qualityBluray576p  = Quality{21, "Bluray-576p", sourceBluray, 576, modifierNone}
	qualityBluray720p  = Quality{6, "Bluray-720p", sourceBluray, 720, modifierNone}
	qualityBluray1080p = Quality{7, "Bluray-1080p", sourceBluray, 1080, modifierNone}
	qualityBluray2160p = Quality{19, "Bluray-2160p", sourceBluray, 2160, modifierNone}
	qualityRemux1080p  = Quality{30, "Remux-1080p", sourceBluray, 1080, modifierRemux}
	qualityRemux2160p  = Quality{31, "Remux-2160p", sourceBluray, 2160, modifierRemux}
	qualityBRDISK      = Quality{22, "BR-DISK", sourceBluray, 1080, modifierBrdisk}
	qualityRAWHD       = Quality{10, "Raw-HD", sourceTv, 1080, modifierRawhd}
	qualityWEBRip480p  = Quality{12, "WEBRip-480p", sourceWebrip, 480, modifierNone}
	qualityWEBRip720p  = Quality{14, "WEBRip-720p", sourceWebrip, 720, modifierNone}
	qualityWEBRip1080p = Quality{15, "WEBRip-1080p", sourceWebrip, 1080, modifierNone}
	qualityWEBRip2160p = Quality{17, "WEBRip-2160p", sourceWebrip, 2160, modifierNone}
)

var allQualities = []Quality{
	qualityUnknown,
	qualityWORKPRINT,
	qualityCAM,
	qualityTELESYNC,
	qualityTELECINE,
	qualityDVDSCR,
	qualityREGIONAL,
	qualitySDTV,
	qualityDVD,
	qualityDVDR,
	qualityHDTV720p,
	qualityHDTV1080p,
	qualityHDTV2160p,
	qualityWEBDL480p,
	qualityWEBDL720p,
	qualityWEBDL1080p,
	qualityWEBDL2160p,
	qualityWEBRip480p,
	qualityWEBRip720p,
	qualityWEBRip1080p,
	qualityWEBRip2160p,
	qualityBluray480p,
	qualityBluray576p,
	qualityBluray720p,
	qualityBluray1080p,
	qualityBluray2160p,
	qualityRemux1080p,
	qualityRemux2160p,
	qualityBRDISK,
	qualityRAWHD,
}

var qualitiesByWeight = []Quality{
	qualityUnknown,
	qualityWORKPRINT,
	qualityCAM,
	qualityTELESYNC,
	qualityTELECINE,
	qualityREGIONAL,
	qualityDVDSCR,
	qualitySDTV,
	qualityDVD,
	qualityDVDR,
	qualityWEBDL480p,
	qualityWEBRip480p,
	qualityBluray480p,
	qualityBluray576p,
	qualityHDTV720p,
	qualityWEBDL720p,
	qualityWEBRip720p,
	qualityBluray720p,
	qualityHDTV1080p,
	qualityWEBDL1080p,
	qualityWEBRip1080p,
	qualityBluray1080p,
	qualityRemux1080p,
	qualityHDTV2160p,
	qualityWEBDL2160p,
	qualityWEBRip2160p,
	qualityBluray2160p,
	qualityRemux2160p,
	qualityBRDISK,
	qualityRAWHD,
}

// Qualities lists Radarr's quality names in default weight order.
func Qualities() []string {
	names := make([]string, 0, len(qualitiesByWeight))
	for _, q := range qualitiesByWeight {
		names = append(names, q.Name)
	}
	return names
}
