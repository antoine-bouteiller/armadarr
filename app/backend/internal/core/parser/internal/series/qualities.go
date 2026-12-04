package series

const (
	sourceUnknown = iota
	sourceTelevision
	sourceTelevisionRaw
	sourceWeb
	sourceWebRip
	sourceDVD
	sourceBluray
	sourceBlurayRaw
)

const (
	detectionUnknown = iota
	detectionName
	detectionExtension
)

// Quality is a Sonarr quality, including its numeric ID, source and resolution.
type Quality struct {
	ID         int
	Name       string
	Source     int
	Resolution int
}

// Revision describes proper, repack, anime version and REAL tags.
type Revision struct {
	Version  int
	Real     int
	IsRepack bool
}

// QualityModel is the detected quality and revision.
type QualityModel struct {
	Quality             Quality
	Revision            Revision
	sourceDetection     int
	resolutionDetection int
	revisionDetection   int
	// Sonarr throws, and so fails the parse, on a version Convert.ToInt32 rejects.
	invalidRevision bool
}

var (
	qualityUnknown          = Quality{0, "Unknown", sourceUnknown, 0}
	qualitySDTV             = Quality{1, "SDTV", sourceTelevision, 480}
	qualityDVD              = Quality{2, "DVD", sourceDVD, 480}
	qualityWEBDL1080p       = Quality{3, "WEBDL-1080p", sourceWeb, 1080}
	qualityHDTV720p         = Quality{4, "HDTV-720p", sourceTelevision, 720}
	qualityWEBDL720p        = Quality{5, "WEBDL-720p", sourceWeb, 720}
	qualityBluray720p       = Quality{6, "Bluray-720p", sourceBluray, 720}
	qualityBluray1080p      = Quality{7, "Bluray-1080p", sourceBluray, 1080}
	qualityWEBDL480p        = Quality{8, "WEBDL-480p", sourceWeb, 480}
	qualityHDTV1080p        = Quality{9, "HDTV-1080p", sourceTelevision, 1080}
	qualityRAWHD            = Quality{10, "Raw-HD", sourceTelevisionRaw, 1080}
	qualityWEBRip480p       = Quality{12, "WEBRip-480p", sourceWebRip, 480}
	qualityBluray480p       = Quality{13, "Bluray-480p", sourceBluray, 480}
	qualityBluray576p       = Quality{22, "Bluray-576p", sourceBluray, 576}
	qualityWEBRip720p       = Quality{14, "WEBRip-720p", sourceWebRip, 720}
	qualityWEBRip1080p      = Quality{15, "WEBRip-1080p", sourceWebRip, 1080}
	qualityHDTV2160p        = Quality{16, "HDTV-2160p", sourceTelevision, 2160}
	qualityWEBRip2160p      = Quality{17, "WEBRip-2160p", sourceWebRip, 2160}
	qualityWEBDL2160p       = Quality{18, "WEBDL-2160p", sourceWeb, 2160}
	qualityBluray2160p      = Quality{19, "Bluray-2160p", sourceBluray, 2160}
	qualityBluray1080pRemux = Quality{20, "Bluray-1080p Remux", sourceBlurayRaw, 1080}
	qualityBluray2160pRemux = Quality{21, "Bluray-2160p Remux", sourceBlurayRaw, 2160}
)

var qualityOrder = []Quality{qualityUnknown, qualitySDTV, qualityWEBRip480p, qualityWEBDL480p, qualityDVD, qualityBluray480p, qualityBluray576p, qualityHDTV720p, qualityHDTV1080p, qualityRAWHD, qualityWEBRip720p, qualityWEBDL720p, qualityBluray720p, qualityWEBRip1080p, qualityWEBDL1080p, qualityBluray1080p, qualityBluray1080pRemux, qualityHDTV2160p, qualityWEBRip2160p, qualityWEBDL2160p, qualityBluray2160p, qualityBluray2160pRemux}

var mediaExtensions = map[string]Quality{
	".webm":   qualityUnknown,
	".m4v":    qualitySDTV,
	".3gp":    qualitySDTV,
	".nsv":    qualitySDTV,
	".ty":     qualitySDTV,
	".strm":   qualitySDTV,
	".rm":     qualitySDTV,
	".rmvb":   qualitySDTV,
	".m3u":    qualitySDTV,
	".ifo":    qualitySDTV,
	".mov":    qualitySDTV,
	".qt":     qualitySDTV,
	".divx":   qualitySDTV,
	".xvid":   qualitySDTV,
	".bivx":   qualitySDTV,
	".nrg":    qualitySDTV,
	".pva":    qualitySDTV,
	".wmv":    qualitySDTV,
	".asf":    qualitySDTV,
	".asx":    qualitySDTV,
	".ogm":    qualitySDTV,
	".ogv":    qualitySDTV,
	".m2v":    qualitySDTV,
	".avi":    qualitySDTV,
	".bin":    qualitySDTV,
	".dat":    qualitySDTV,
	".dvr-ms": qualitySDTV,
	".mpg":    qualitySDTV,
	".mpeg":   qualitySDTV,
	".mp4":    qualitySDTV,
	".avc":    qualitySDTV,
	".vp3":    qualitySDTV,
	".svq3":   qualitySDTV,
	".nuv":    qualitySDTV,
	".viv":    qualitySDTV,
	".dv":     qualitySDTV,
	".fli":    qualitySDTV,
	".flv":    qualitySDTV,
	".wpl":    qualitySDTV,
	".img":    qualityDVD,
	".iso":    qualityDVD,
	".vob":    qualityDVD,
	".mkv":    qualityHDTV720p,
	".ts":     qualityHDTV720p,
	".wtv":    qualityHDTV720p,
	".m2ts":   qualityBluray720p,
}

// Qualities lists Sonarr's default quality names in ascending weight order.
func Qualities() []string {
	names := make([]string, 0, len(qualityOrder))
	for _, q := range qualityOrder {
		names = append(names, q.Name)
	}
	return names
}
