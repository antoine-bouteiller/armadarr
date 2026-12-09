package grabbing

import (
	"container/list"
	"crypto/rand"
	"slices"
	"sync"
	"time"

	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

const (
	handleLifetime = 30 * time.Minute
	maxHandles     = 2048
)

type cachedOffer struct {
	handle  string
	target  core.Target
	release indexers.Release
	matches bool
	reasons []string
	until   time.Time
	timer   *time.Timer
	elem    *list.Element
	busy    bool
}

type offerCache struct {
	mu      sync.Mutex
	byToken map[string]*cachedOffer
	order   list.List
}

// add publishes an entire search at once; an older result can never evict a row from this batch.
func (c *offerCache) add(target core.Target, offers []core.Offer) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.byToken)+len(offers) > maxHandles {
		c.remove(c.order.Front().Value.(*cachedOffer))
	}
	until := time.Now().Add(handleLifetime)
	handles := make([]string, 0, len(offers))
	for i := range offers {
		offer := &offers[i]
		entry := &cachedOffer{
			handle: c.token(), target: target, release: offer.Release, matches: offer.MatchesTarget,
			reasons: slices.Clone(offer.Reasons), until: until,
		}
		entry.elem = c.order.PushBack(entry)
		c.byToken[entry.handle] = entry
		entry.timer = time.AfterFunc(time.Until(until), func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if entry.elem != nil {
				c.remove(entry)
			}
		})
		handles = append(handles, entry.handle)
	}
	return handles
}

// acquire reserves a handle until finish. Don't let concurrent clicks submit twice or use a
// previous display's acknowledgement after a changed evaluation.
func (c *offerCache) acquire(handle string) (entry *cachedOffer, busy bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry = c.byToken[handle]
	if entry == nil {
		return nil, false
	}
	if !time.Now().Before(entry.until) {
		c.remove(entry)
		return nil, false
	}
	if entry.busy {
		return nil, true
	}
	entry.busy = true
	return entry, false
}

// finish releases the reservation, consumes a successful handle, or rotates it when its
// visible evaluation changes. Rotation never resets the expiry or changes the source or target.
func (c *offerCache) finish(entry *cachedOffer, success bool, updated *core.Offer) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry.busy = false
	if entry.elem == nil {
		return ""
	}
	if success || !time.Now().Before(entry.until) {
		c.remove(entry)
		return ""
	}
	if updated == nil {
		return ""
	}
	token := c.token()
	delete(c.byToken, entry.handle)
	entry.handle = token
	entry.matches = updated.MatchesTarget
	entry.reasons = slices.Clone(updated.Reasons)
	c.byToken[token] = entry
	return token
}

// Caller holds mu.
func (c *offerCache) remove(entry *cachedOffer) {
	delete(c.byToken, entry.handle)
	c.order.Remove(entry.elem)
	entry.elem = nil
	entry.timer.Stop()
}

func (c *offerCache) token() string {
	for {
		if token := rand.Text(); c.byToken[token] == nil {
			return token
		}
	}
}
