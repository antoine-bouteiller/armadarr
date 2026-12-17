// Package subtitlewire maps catalogued subtitle files to shared RPC responses.
package subtitlewire

import (
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

// Encode returns the subtitle row, omitting its generation when unconfirmed.
func Encode(sub library.SubtitleFile) *pb.LibrarySubtitleFile {
	row := &pb.LibrarySubtitleFile{
		Id: sub.ID, Path: sub.Path, Language: sub.Language, Forced: sub.Forced, HearingImpaired: sub.HearingImpaired, Origin: sub.Origin, Verdict: sub.Verdict,
	}
	if generation := sub.Generation; generation != nil {
		row.Generation = &pb.SubtitleGeneration{
			Device: generation.Device, Inode: generation.Inode, SizeBytes: generation.SizeBytes, MtimeNs: generation.MTimeNS,
		}
	}
	return row
}
