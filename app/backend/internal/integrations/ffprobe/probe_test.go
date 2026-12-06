package ffprobe_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func probeStub(t *testing.T, script string) *ffprobe.Prober {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "ffprobe")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nset -eu\n"+script), 0o700); err != nil { //nolint:gosec // The test launches this fixture executable.
		t.Fatal(err)
	}
	return ffprobe.New(exe)
}

func openMedia(t *testing.T) *os.File {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "Show - 'Special' *.mkv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	if _, err := file.WriteString("media bytes"); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestProbeNormalizesOnlyMediaTracksFromTheOpenFile(t *testing.T) {
	file := openMedia(t)
	if err := os.Rename(file.Name(), file.Name()+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "outside.mkv"), file.Name()); err != nil {
		t.Fatal(err)
	}
	probe := probeStub(t, `
protocols=unknown
track=streams
input=unknown
while [ "$#" -gt 0 ]; do
  case "$1" in
    -protocol_whitelist) protocols="$2"; shift ;;
    -select_streams) track="$2"; shift ;;
    -i) input="$2"; shift ;;
  esac
  shift
done
[ "$protocols" = file ]
[ "$(cat "$input")" = 'media bytes' ]
case "$track" in
  streams) cat <<'JSON'
{"format":{"format_name":"matroska,webm"},"streams":[
  {"index":5,"codec_type":"subtitle","codec_name":"subrip","disposition":{"forced":1,"hearing_impaired":1}},
  {"index":7,"codec_type":"video","codec_name":"av1","bits_per_raw_sample":"12","pix_fmt":"p010le"},
  {"index":1,"codec_type":"attachment"},
  {"index":4,"codec_type":"video","codec_name":"hevc","profile":"Main 10","width":3840,"height":2160,"pix_fmt":"p010le","bits_per_raw_sample":"N/A","color_transfer":"smpte2084","color_primaries":"bt2020","side_data_list":[{"side_data_type":"DOVI configuration record","dv_profile":8},{"side_data_type":"Stereo 3D"}]},
  {"index":2,"codec_type":"audio","codec_name":"truehd","profile":"Dolby TrueHD + Dolby Atmos","channels":8,"channel_layout":"7.1","tags":{"language":"jpn","title":"Original"},"disposition":{"default":1}}
],"pixel_formats":[{"name":"p010le","components":[{"bit_depth":10}]}]}
JSON
  ;;
  4) printf '%s\n' '{"frames":[{"side_data_list":[{"side_data_type":"HDR Dynamic Metadata SMPTE2094-40 (HDR10+)"}]}]}' ;;
  7) printf '%s\n' '{"frames":[{},{"side_data_list":[{"side_data_type":"HDR Dynamic Metadata SMPTE2094-40 (HDR10+)"}]}]}' ;;
  *) exit 2 ;;
esac
`)
	got, err := probe.Probe(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	want := ffprobe.Snapshot{Container: "matroska,webm", Tracks: []ffprobe.Track{
		{Index: 2, Kind: "audio", Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Language: "jpn", Title: "Original", Channels: 8, ChannelLayout: "7.1", Default: true},
		{Index: 4, Kind: "video", Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10, ColorTransfer: "smpte2084", ColorPrimaries: "bt2020", DolbyVisionProfile: 8, HDR10Plus: true, Stereo3D: true},
		{Index: 5, Kind: "subtitle", Codec: "subrip", Forced: true, HearingImpaired: true},
		{Index: 7, Kind: "video", Codec: "av1", BitDepth: 12},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Probe returned %+v, want %+v", got, want)
	}
}

func TestProbeRejectsUnusableOutputAndProcessFailure(t *testing.T) {
	for _, test := range []struct{ name, script, want string }{
		{"over output limit", `exec head -c 1048577 /dev/zero`, "output exceeds 1 MiB"},
		{"malformed JSON", `printf '%s' '{'`, "decode ffprobe"},
		{"no container", `printf '%s' '{}'`, "container"},
		{"process failure", `exit 42`, "exit status 42"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := probeStub(t, test.script).Probe(t.Context(), openMedia(t))
			if err == nil || !strings.Contains(err.Error(), test.want) || got.Container != "" || len(got.Tracks) != 0 {
				t.Fatalf("Probe returned %+v, %v, want empty snapshot and an error containing %q", got, err, test.want)
			}
		})
	}
}

func TestProbeHonorsTheCallerDeadline(t *testing.T) {
	probe := probeStub(t, `exec sleep 30`)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := probe.Probe(ctx, openMedia(t)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Probe returned %v, want context deadline", err)
	}
}
