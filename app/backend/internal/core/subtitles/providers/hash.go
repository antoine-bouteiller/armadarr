package providers

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// MovieHash computes optional release evidence from an already validated video descriptor.
// It does not change the descriptor's offset or establish the video's identity.
func MovieHash(video io.ReaderAt, size int64) string {
	const chunkSize = 64 << 10
	if size < 2*chunkSize {
		return ""
	}
	buf := make([]byte, chunkSize)
	fileSize := uint64(size) //nolint:gosec // minimum size checked above
	hash := fileSize
	for _, offset := range []int64{0, size - chunkSize} {
		if n, err := video.ReadAt(buf, offset); n != len(buf) || (err != nil && !errors.Is(err, io.EOF)) {
			return ""
		}
		first := binary.LittleEndian.Uint64(buf)
		repeated := true
		for at := 0; at < len(buf); at += 8 {
			word := binary.LittleEndian.Uint64(buf[at:])
			hash += word
			repeated = repeated && word == first
		}
		if repeated {
			return ""
		}
	}
	if hash == fileSize {
		return ""
	}
	return fmt.Sprintf("%016x", hash)
}

// WantsMovieHash reports whether a currently eligible account opts into hash evidence.
// Call it and MovieHash outside the catalog lock; Candidates rechecks eligibility on admission.
func (p *Providers) WantsMovieHash(ctx context.Context, query Query) (bool, error) {
	accounts, err := p.store.list(ctx)
	if err != nil {
		return false, err
	}
	for _, config := range accounts {
		driver := p.drivers[config.Kind]
		if !config.Settings.UseHash || driver == nil || !searchEligible(config, driver, query) {
			continue
		}
		state, err := p.lock(ctx, config.ID)
		if err != nil {
			return false, err
		}
		saved, err := p.store.get(ctx, config.ID)
		if errors.Is(err, ErrNotFound) {
			p.setKnown(state, false)
		}
		now := p.now()
		wanted := err == nil && saved.Settings.UseHash && searchEligible(saved.Config, driver, query) &&
			!now.Before(state.quotaUntil) && (query.Interactive || !now.Before(state.backoff))
		p.unlock(config.ID, state)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return false, err
		}
		if wanted {
			return true, nil
		}
	}
	return false, ctx.Err()
}
