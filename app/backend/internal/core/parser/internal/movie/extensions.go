package movie

import (
	"strings"

	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

var fileExtensionRegex = rx.MustCompile(`\.[a-z0-9]{2,4}$`, regexp2.IgnoreCase)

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
	".mkv":    qualityWEBDL720p,
	".mk3d":   qualityWEBDL720p,
	".ts":     qualitySDTV,
	".wtv":    qualitySDTV,
	".m2ts":   qualityBluray720p,
}

func removeFileExtension(s *rx.Session, title string) string {
	return s.ReplaceFunc(fileExtensionRegex, title, func(m regexp2.Match) string {
		suffix := m.String()
		extension := strings.ToLower(suffix)
		if _, ok := mediaExtensions[extension]; ok || extension == ".par2" || extension == ".nzb" {
			return ""
		}
		return suffix
	})
}

func qualityForExtension(extension string) Quality {
	if q, ok := mediaExtensions[strings.ToLower(extension)]; ok {
		return q
	}
	return qualityUnknown
}

func pathExtension(path string) string {
	i := strings.LastIndexByte(path, '.')
	if i == -1 || i == len(path)-1 {
		return ""
	}
	return path[i:]
}
