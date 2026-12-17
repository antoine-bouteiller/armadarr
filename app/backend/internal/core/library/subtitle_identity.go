package library

import (
	"os"
	"time"
)

// MatchesIdentity reports whether an observed regular file matches all four stored identity
// fields. A missing device or inode never matches. Only the catalog drops sub-microseconds.
func (s SubtitleFile) MatchesIdentity(observed FileIdentity) bool {
	return s.Device != nil && s.Inode != nil && *s.Device == observed.Device && *s.Inode == observed.Inode &&
		s.SizeBytes == observed.SizeBytes && s.ModifiedAt.Equal(subtitleCatalogModifiedAt(observed))
}

func (s SubtitleFile) currentGeneration() *FileIdentity {
	if s.Device == nil || s.Inode == nil {
		return nil
	}
	info, err := os.Lstat(s.Path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	observed := IdentifyFile(info)
	if !s.MatchesIdentity(observed) {
		return nil
	}
	return &observed
}

func subtitleCatalogModifiedAt(observed FileIdentity) time.Time {
	return time.Unix(0, observed.MTimeNS).Truncate(time.Microsecond)
}

func subtitleCatalogBits(value uint64) *int64 {
	return new(int64(value)) //nolint:gosec // preserve the unsigned bit pattern in PostgreSQL bigint
}

func subtitleIdentityBits(value *int64) *uint64 {
	if value == nil {
		return nil
	}
	return new(uint64(*value)) //nolint:gosec // recover the original unsigned bit pattern
}
