package main

import (
	"math"
	"runtime/debug"
	"testing"
)

func TestMemoryLimitDefaultsUnlessGOMEMLIMITIsSet(t *testing.T) {
	prev := debug.SetMemoryLimit(math.MaxInt64)
	t.Cleanup(func() { debug.SetMemoryLimit(prev) })

	applyMemoryLimit(func(key string) string {
		if key == "GOMEMLIMIT" {
			return "1GiB"
		}
		return ""
	})
	if got := debug.SetMemoryLimit(-1); got != math.MaxInt64 {
		t.Fatalf("with GOMEMLIMIT set, limit = %d, want it untouched", got)
	}

	applyMemoryLimit(func(string) string { return "" })
	if got := debug.SetMemoryLimit(-1); got != defaultMemoryLimit {
		t.Fatalf("without GOMEMLIMIT, limit = %d, want %d", got, defaultMemoryLimit)
	}
}
