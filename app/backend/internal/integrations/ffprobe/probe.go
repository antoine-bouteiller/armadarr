// Package ffprobe reads normalized tracks from a local media file.
package ffprobe

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Snapshot holds the container and recognized embedded tracks.
type Snapshot struct {
	Container string  `json:"container"`
	Tracks    []Track `json:"tracks"`
}

// Track is a video, audio or subtitle stream. Omitted fields are unknown or unset.
type Track struct {
	Index              int    `json:"index"`
	Kind               string `json:"kind"`
	Codec              string `json:"codec,omitempty"`
	Profile            string `json:"profile,omitempty"`
	Language           string `json:"language,omitempty"`
	Title              string `json:"title,omitempty"`
	Width              int    `json:"width,omitempty"`
	Height             int    `json:"height,omitempty"`
	BitDepth           int    `json:"bit_depth,omitempty"`
	ColorTransfer      string `json:"color_transfer,omitempty"`
	ColorPrimaries     string `json:"color_primaries,omitempty"`
	DolbyVisionProfile int    `json:"dolby_vision_profile,omitempty"`
	HDR10Plus          bool   `json:"hdr10_plus,omitempty"`
	Stereo3D           bool   `json:"stereo_3d,omitempty"`
	Channels           int    `json:"channels,omitempty"`
	ChannelLayout      string `json:"channel_layout,omitempty"`
	Default            bool   `json:"default,omitempty"`
	Forced             bool   `json:"forced,omitempty"`
	HearingImpaired    bool   `json:"hearing_impaired,omitempty"`
}

// Prober runs the executable resolved by the server at startup.
type Prober struct{ executable string }

// New uses the given ffprobe executable.
func New(executable string) *Prober { return &Prober{executable: executable} }

const (
	probeTimeout = 30 * time.Second
	outputLimit  = 1 << 20
	// Never name "component": frame side data shares the section name, and ffprobe then decodes every frame.
	streamFields = "format=format_name:stream=index,codec_type,codec_name,profile,width,height,pix_fmt,bits_per_raw_sample,color_transfer,color_primaries,channels,channel_layout" +
		":stream_tags=language,title:stream_disposition=default,forced,hearing_impaired:stream_side_data=side_data_type,dv_profile:pixel_format=name"
)

// Probe reads one open regular file within a single output and time budget.
func (p *Prober) Probe(ctx context.Context, file *os.File) (Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	output := probeOutput{remaining: outputLimit}
	var media probeMedia
	if err := p.read(ctx, file, &output, &media, "-show_streams", "-show_format", "-show_pixel_formats", "-show_entries", streamFields); err != nil {
		return Snapshot{}, err
	}
	if media.Format.Name == "" {
		return Snapshot{}, errors.New("ffprobe returned no container")
	}
	result := Snapshot{Container: media.Format.Name, Tracks: make([]Track, 0, len(media.Streams))}
	for _, stream := range media.Streams {
		track := stream.baseTrack()
		switch track.Kind {
		case "video":
			track.Width, track.Height = stream.Width, stream.Height
			track.ColorTransfer, track.ColorPrimaries = stream.ColorTransfer, stream.ColorPrimaries
			track.BitDepth, _ = strconv.Atoi(stream.RawDepth)
			if track.BitDepth <= 0 {
				track.BitDepth = media.pixelDepth(stream.PixelFormat)
			}
			for _, side := range stream.SideData {
				track.DolbyVisionProfile = cmp.Or(track.DolbyVisionProfile, side.DolbyVisionProfile)
				track.Stereo3D = track.Stereo3D || side.Type == "Stereo 3D"
			}
			var frames frameResponse
			if err := p.read(ctx, file, &output, &frames, "-select_streams", strconv.Itoa(track.Index), "-read_intervals", "%+#1", "-show_frames", "-show_entries", "frame_side_data=side_data_type"); err != nil {
				return Snapshot{}, err
			}
			if len(frames.Frames) != 0 {
				for _, side := range frames.Frames[0].SideData {
					track.HDR10Plus = track.HDR10Plus || strings.Contains(side.Type, "HDR10+")
					track.Stereo3D = track.Stereo3D || side.Type == "Stereo 3D"
				}
			}
		case "audio":
			track.Channels, track.ChannelLayout = stream.Channels, stream.ChannelLayout
		case "subtitle":
		default:
			continue
		}
		result.Tracks = append(result.Tracks, track)
	}
	slices.SortFunc(result.Tracks, func(a, b Track) int { return cmp.Compare(a.Index, b.Index) })
	return result, nil
}

// Duration reads the container runtime without changing the persisted snapshot.
func (p *Prober) Duration(ctx context.Context, file *os.File) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	var result struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := p.read(ctx, file, &probeOutput{remaining: outputLimit}, &result, "-show_entries", "format=duration"); err != nil {
		return 0, err
	}
	duration, err := time.ParseDuration(result.Format.Duration + "s")
	if err != nil || duration < 0 {
		return 0, fmt.Errorf("invalid container duration %q", result.Format.Duration)
	}
	return duration, nil
}

func (p *Prober) read(ctx context.Context, file *os.File, output *probeOutput, result any, options ...string) error {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind probe input: %w", err)
	}
	args := append([]string{"-v", "error", "-protocol_whitelist", "fd", "-of", "json"}, options...)
	args = append(args, "-i", "fd:")
	cmd := exec.CommandContext(ctx, p.executable, args...) //nolint:gosec // Startup resolves the executable and probing uses an open file.
	output.data.Reset()
	cmd.Stdin, cmd.Stdout = file, output
	if err := cmd.Run(); err != nil {
		if output.exceeded {
			return errOutputLimit
		}
		return fmt.Errorf("ffprobe: %w", cmp.Or(ctx.Err(), err))
	}
	if err := json.Unmarshal(output.data.Bytes(), result); err != nil {
		return fmt.Errorf("decode ffprobe: %w", err)
	}
	return nil
}

var errOutputLimit = errors.New("ffprobe output exceeds 1 MiB")

type probeOutput struct {
	data      bytes.Buffer
	remaining int
	exceeded  bool
}

func (o *probeOutput) Write(chunk []byte) (int, error) {
	if len(chunk) > o.remaining {
		o.exceeded = true
		return 0, errOutputLimit
	}
	o.remaining -= len(chunk)
	return o.data.Write(chunk)
}

type probeMedia struct {
	Format struct {
		Name string `json:"format_name"`
	} `json:"format"`
	Streams      []stream      `json:"streams"`
	PixelFormats []pixelFormat `json:"pixel_formats"`
}

type pixelFormat struct {
	Name       string `json:"name"`
	Components []struct {
		Depth int `json:"bit_depth"`
	} `json:"components"`
}

func (m probeMedia) pixelDepth(name string) int {
	for _, format := range m.PixelFormats {
		if format.Name == name {
			depth := 0
			for _, c := range format.Components {
				depth = max(depth, c.Depth)
			}
			return depth
		}
	}
	return 0
}

type stream struct {
	Index          int        `json:"index"`
	Kind           string     `json:"codec_type"`
	Codec          string     `json:"codec_name"`
	Profile        string     `json:"profile"`
	Width          int        `json:"width"`
	Height         int        `json:"height"`
	PixelFormat    string     `json:"pix_fmt"`
	RawDepth       string     `json:"bits_per_raw_sample"`
	ColorTransfer  string     `json:"color_transfer"`
	ColorPrimaries string     `json:"color_primaries"`
	Channels       int        `json:"channels"`
	ChannelLayout  string     `json:"channel_layout"`
	SideData       []sideData `json:"side_data_list"`
	Tags           struct {
		Language string `json:"language"`
		Title    string `json:"title"`
	} `json:"tags"`
	Disposition struct {
		Default         int `json:"default"`
		Forced          int `json:"forced"`
		HearingImpaired int `json:"hearing_impaired"`
	} `json:"disposition"`
}

func (s stream) baseTrack() Track {
	return Track{
		Index: s.Index, Kind: s.Kind, Codec: s.Codec, Profile: s.Profile, Language: s.Tags.Language, Title: s.Tags.Title,
		Default: s.Disposition.Default != 0, Forced: s.Disposition.Forced != 0, HearingImpaired: s.Disposition.HearingImpaired != 0,
	}
}

type sideData struct {
	Type               string `json:"side_data_type"`
	DolbyVisionProfile int    `json:"dv_profile"`
}

type frameResponse struct {
	Frames []struct {
		SideData []sideData `json:"side_data_list"`
	} `json:"frames"`
}
