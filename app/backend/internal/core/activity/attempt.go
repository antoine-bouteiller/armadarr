package activity

import "slices"

type attempt struct {
	media  Media
	hashes []string
}

// UncertainGrab also fences overlapping submissions routed to other clients.
func (locked *Locked) UncertainGrab(media Media, hashes []string) {
	locked.Uncertain()
	media.EpisodeIDs = slices.Clone(media.EpisodeIDs)
	locked.s.mu.Lock()
	defer locked.s.mu.Unlock()
	locked.s.attempts[locked.id] = attempt{media: media, hashes: slices.Clone(hashes)}
}

// Unresolved reports an unconfirmed Add with the same identity or overlapping coverage.
func (s *Store) Unresolved(media Media, hashes ...string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, pending := range s.attempts {
		if slices.ContainsFunc(hashes, func(hash string) bool { return slices.Contains(pending.hashes, hash) }) {
			return true
		}
		if media.MovieID != 0 && media.MovieID == pending.media.MovieID ||
			media.SeriesID != 0 && media.SeriesID == pending.media.SeriesID && slices.ContainsFunc(media.EpisodeIDs, func(id int32) bool {
				return slices.Contains(pending.media.EpisodeIDs, id)
			}) {
			return true
		}
	}
	return false
}

// ForgetAttempt retires the fence when its client configuration is deleted, not just stopped.
func (locked *Locked) ForgetAttempt() {
	locked.s.mu.Lock()
	defer locked.s.mu.Unlock()
	delete(locked.s.attempts, locked.id)
}
