package providers

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestMovieHash(t *testing.T) {
	boundary := make([]byte, 131072)
	binary.LittleEndian.PutUint64(boundary, 3)
	binary.LittleEndian.PutUint64(boundary[len(boundary)-8:], 5)
	larger := make([]byte, 131080)
	binary.LittleEndian.PutUint64(larger, 3)
	binary.LittleEndian.PutUint64(larger[65536:], 7)
	binary.LittleEndian.PutUint64(larger[131072:], 5)
	sizeOnly := bytes.Clone(boundary)
	binary.LittleEndian.PutUint64(sizeOnly[131064:], ^uint64(2))
	repeated := bytes.Clone(boundary)
	for offset := 0; offset < 65536; offset += 8 {
		binary.LittleEndian.PutUint64(repeated[offset:], 3)
	}
	for _, tc := range []struct {
		name string
		data []byte
		size int64
		want string
	}{
		{"end relative to file size", larger, 131080, "0000000000020010"},
		{"minimum size", boundary, 131072, "0000000000020008"},
		{"below minimum", boundary[:131071], 131071, ""},
		{"short read", boundary[:131071], 131072, ""},
		{"sum wraps to size", sizeOnly, 131072, ""},
		{"repeated first chunk", repeated, 131072, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := MovieHash(bytes.NewReader(tc.data), tc.size); got != tc.want {
				t.Fatalf("MovieHash = %q, want %q", got, tc.want)
			}
		})
	}
}
