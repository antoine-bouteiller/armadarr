package library

// IsScanVideo reports whether a name has a video extension the library inventories.
func IsScanVideo(name string) bool { return isScanVideo(name) }

// IsPlexExtras reports whether a directory name is reserved for Plex extras.
func IsPlexExtras(name string) bool { return plexExtras(name) }

// ParseScanSidecar applies the inventory's external subtitle naming rules.
func ParseScanSidecar(video, subtitle string) (language string, forced, hearingImpaired, ok bool) {
	name, ok := parseSidecar(video, subtitle)
	return name.language, name.forced, name.hearingImpaired, ok
}
