---
title: Subtitle Checks
status: implemented
author: Antoine Bouteiller
date: 2026-12-14
module:
  - app/backend/internal/core/subtitles/check
  - app/backend/internal/core/transcoding/srt.go
  - app/backend/internal/integrations/ffmpeg
  - app/backend/internal/integrations/ffprobe
  - app/backend/internal/integrations/vad
  - flake.nix
  - README.md
related:
  - docs/subtitles/subtitles.spec.md
  - docs/database_schema.spec.md
  - docs/transcoding.spec.md
  - docs/importing.spec.md
---

## Why

Autoscan's audit of 81 `invalid` subtitles found 33 in sync, condemned by unverified or
differently segmented siblings. Its version-3 scan then judged each English track against sampled
speech of the original audio, one sampled window at a time. On 2026-12-14 it had left 186 of 734
English tracks `inconclusive`, and replaying its code on their current files decided none of them.
Armadarr checks a provider subtitle once, before writing it, and any library file on Validate
(`docs/subtitles/subtitles.spec.md` `[PI-6]`). It wants one full language per file, so each check
compares one track with the video's speech, without a reference track.

## Design

- `[PI-1]` A timing verdict uses speech from the same video, never another subtitle.
- `[PI-2]` A verdict judges the observed video generation and the exact sidecar bytes. Validate
  commits nothing if either changed between read and publication. Size and mtime alone cannot
  establish identity (`docs/importing.spec.md` `[CT-4]`).

| Decision               | Choice                                                                                                                                                                                                                                                                                                                                                                                  |
| ---------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Where         | Check provider candidates before writing and library sidecars on Validate. Run Shape only on torrent sidecars during import. Do not check translations or extracted sidecars on arrival.                                                                                                                                                                                                |
| `[KD-2]` Shape         | Use the complete SubRip grammar and summed cue durations of `parseSRT` in `app/backend/internal/core/transcoding/srt.go`. Do not merge overlaps for this sum. Fewer than 3 cues per video minute **or** less than 15% screen time is sparse. Apply `[CT-1]` before decoding speech.                                                                                                     |
| `[KD-3]` Speech sample | Match audio tags to the effective original language with `library.NormalizeLanguage`. Sample only when exactly one stream matches. Use its absolute `ffprobe.Track.Index`. A missing or ambiguous match is `inconclusive` (`audio_stream`) without decoding. Sample lazily and share one batch across candidates of the same video.                                                     |
| `[KD-4]` Joint fit     | Score a joint offset and ratio across the informative windows using `[CT-3]`. Fit evidence is not evidence of dialogue content.                                                                                                                                                                                                                                                         |
| `[KD-5]` Verdicts      | Apply the ordered rules in `[CT-2]`. Truncation uses the greatest cue end mapped to media time by the winning fit before any repair. An out-of-tolerance drift remains unconfirmed even after rewriting its cues.                                                                                                                                                                       |
| `[KD-6]` Repair        | Apply `t ↦ (t − offset) / ratio` to both ends of every cue only where `[CT-2]` calls for repair. Drop cues ending at or before zero, clamp a crossing start to zero, then round to the nearest millisecond. Preserve retained text. Validate publishes the repair, installed identity, verdict and one `subtitle_repaired` event through `docs/subtitles/subtitles.spec.md` `[CT-3.1]`. |
| `[KD-7]` Errors        | An operational check error is not a verdict. On download follow `docs/subtitles/subtitles.spec.md` `[CT-3.1]`. Validate returns the error and changes nothing. A canceled operation does not authorize a write.                                                                                                                                                                         |

### Speech detector comparison

All rows detect speech without transcription. Local timings are p50 and p95 wall time on an Apple M5
with one inference thread. The inputs were the same 48 predecoded ~40 s PCM windows from six
titles in the local `subtitle-audit` fixtures (tracks `2`, `5`, `74`, `96`, `123`, `c3`). FFmpeg is
not timed. A subprocess row starts a new process and loads the model for every window. A warm row
reuses a loaded session but resets the recurrent state and audio context for each window.

| VAD path                                                                        |                                                    p50 / p95 per window | Integration and deployment                                                                                                                                                                                              |
| ------------------------------------------------------------------------------- | ----------------------------------------------------------------------: | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| whisper.cpp 1.9.5, Silero v5.1.2 GGML                                           |                                                            120 / 129 ms | One subprocess per window with centisecond output. Upstream owns the model, framing and segment assembly. No ASR weights or Go native bindings. The stock Nix closure adds 809 MiB over FFmpeg.                         |
| whisper.cpp 1.9.5, Silero v6.2.0 GGML                                           |                                                            124 / 131 ms | Same integration with a different model. In the paired run, v5.1.2 took 125 / 137 ms and the two masks agreed on 96.0% of bins. Similar latency is not evidence that the upgrade preserves verdicts.                    |
| **Standalone Silero v5.1 ONNX, native ONNX Runtime 1.27.1** (`[CT-4]`)          | 84 / 86 ms warm; 191 / 206 ms as a fresh Python subprocess (16 windows) | The C++ helper handles framing, state and interval assembly. It loads one session per video without adding Python or native bindings to Go. The stock Nix runtime adds 248 MiB over FFmpeg before the helper and model. |
| Standalone Silero v5.1 ONNX, Autoscan's WASM adapter (`onnxruntime-web` 1.31.1) |                                                       163 / 171 ms warm | Autoscan embeds WASM and model assets in its Bun binary. Reusing that adapter needs a Bun helper. A Go WASM port would need separate qualification.                                                                     |

The GGML CLI and the native ONNX prototype agreed on 99.2% of 100 ms speech or non-speech bins
(speech intersection over union: 98.5%). This measures agreement, not accuracy. Warm ONNX took
30% less wall time per window than the GGML subprocess on the M5. These figures do not measure
the batched C++ helper on the deployment CPU (`[C-5.1]`).

### Whisper transcription for word alignment

Whisper ASR is not another VAD backend. It returns words with timestamps, which can identify
which dialogue a cue corresponds to when speech intervals cannot (`[C-3]`). It would add the
`whisper-cpp` runtime, ASR weights, timestamp parsing and a language-aware cue matcher.
It is not part of the shipping check. A direct word match requires audio and cues in the same
language.

Local runs used `whisper-cli` 1.9.5 with four threads, `-nfa -dtw <model> -l en -ml 1 -sow -ojf`
and a fresh process per window. Metal timings use windows `0`, `2`, `4` and `6` of the six titles
above (24 windows). CPU-only timings (`-ng`) use window `0` of each title (6 windows). The audit's
cue matcher labels a window with at least 10 candidate words and an offset peak at least 1.5× its
runner-up. Offset agreement with `small.en` is not accuracy against human labels.

| Whisper model           |            GGML weights | Metal median | CPU median | Matches within 1 s of `small.en` | False offsets on the wrong episode |
| ----------------------- | ----------------------: | -----------: | ---------: | -------------------------------- | ---------------------------------: |
| `tiny.en`               |                  75 MiB |       0.60 s |     1.49 s | 20 of 20                         |                             1 of 4 |
| `base.en`               |                 142 MiB |       0.78 s |     3.16 s | 20 of 20                         |                             1 of 4 |
| `small.en`              |                 466 MiB |       1.60 s |    11.83 s | Reference (20 windows)           |                             0 of 4 |
| `medium` or `medium.en` |                 1.5 GiB |      Not run |    Not run | —                                |                                  — |
| `large-v3`              |                 2.9 GiB |      Not run |    Not run | —                                |                                  — |
| `large-v3-turbo`        | 1.5 GiB (547 MiB at Q5) |      Not run |    Not run | —                                |                                  — |

[Weight sizes](https://github.com/ggml-org/whisper.cpp/blob/v1.9.5/models/README.md) are separate
from the runtime closure. [OpenAI's English A100 transcription benchmark](https://github.com/openai/whisper#available-models-and-languages)
rates `medium` at about 2× and `turbo` at about 8× the speed of `large`. It does not measure DTW
or predict CPU latency. `tiny`, `base` and `small` without `.en` are multilingual but were not
run here. Keep `small.en` as the English audit reference. The faster models recovered the same
20 offsets on this sample, but neither abstained on all four windows of the wrong-episode subtitle
(Suits S02E01).

`whisper-cli --vad` runs Silero as a prefilter **before** ASR, not instead of it. In whisper.cpp
1.9.5, the CLI maps segment times back to the source but exports raw `t_dtw` on the shortened
timeline ([source](https://github.com/ggml-org/whisper.cpp/blob/v1.9.5/examples/cli/cli.cpp)).
With `small.en`, the filter reduced median Metal wall time from 1.60 s to 1.41 s, but only 3 of
20 reference offsets still matched within 1 s. In Fleabag S01E05 window 0, one segment started
at 38.39 s but its first DTW token was at 22.46 s. Do not use `--vad` with the audit's raw DTW
matcher. A future prefilter would need a tested mapping back to the original timestamps.

## Outcome

- `[SO-1]` Full checks share one offline Silero invocation for a video's provider candidates in
  a search. A detector double can supply intervals through the same interface.
  — demonstrated by `[VC-5]`, `[VC-6]` and `docs/subtitles/subtitles.spec.md` `[VC-2]`
- `[SO-2]` The checker keeps timing evidence on the video's presentation clock and separates
  repairable offsets from missing tails. A rejected or stale result cannot rewrite a file.
  — demonstrated by `[VC-1]`, `[VC-2]`, `[VC-3]`, `[VC-4]`, `[VC-6]`, `[VC-7]`
- `[SO-3]` The latest successful Validate determines the file's verdict, even after a repair.
  — demonstrated by `[VC-8]`

## Contracts

### [CT-1] Checker

Kind: api · Anchor: `app/backend/internal/core/subtitles/check/check.go#Shape`, `app/backend/internal/core/subtitles/check/sample.go#Sample`

```go
// app/backend/internal/core/subtitles/check/check.go
type Verdict string // passed, invalid or inconclusive

type Subtitle struct {
	SRT    []byte
	Forced bool
}

type Video struct {
	File             *os.File           // validated, seekable descriptor for this video generation
	Snapshot         *ffprobe.Snapshot  // audio streams and their absolute indices
	OriginalLanguage string             // the title's effective original language
}

// Speech is the sampled speech of one video ([KD-3]), shared by every candidate checked for it.
type Speech struct {
	Windows []Window // nil: no single original-language stream; empty non-nil: no usable coverage
}

type Window struct {
	Start  time.Duration
	Length time.Duration
	Speech [][2]time.Duration // media time
}

type Result struct {
	Verdict Verdict
	// invalid: "forced_shape", "full_shape", "truncated";
	// inconclusive: "weak_fit", "drift", "unconfirmed_repair", "audio_stream", "not_subrip"; "" when passed
	Reason string
	Repair *Fit   // the applied repair, nil when none
	SRT    []byte // the bytes to keep: repaired when Repair is set
}

type Fit struct {
	Offset time.Duration // c: > 0 means the track is late
	Ratio  float64
	Margin float64
}

type VAD interface {
	Detect(ctx context.Context, wavPaths []string) ([][][2]time.Duration, error)
}

func Sample(ctx context.Context, video Video, runtime time.Duration, vad VAD) (Speech, error)

// Check judges sub against speech without I/O.
func Check(sub Subtitle, runtime time.Duration, speech Speech) (Result, error)

// Shape runs only the shape check ([KD-2]): no audio is read and Result.SRT is sub.SRT. Check
// starts with it.
func Shape(sub Subtitle, runtime time.Duration) (Result, error)
```

Use the descriptor boundary in `app/backend/internal/integrations/ffmpeg/ffmpeg.go`. Rewind before
each invocation. Do not decode concurrently on that descriptor. Neither `ffprobe.Snapshot` nor
`Prober.Duration` supplies frame timestamps. Establish coverage from presentation timestamps
during decode, not from seek success, output byte count or the first returned audio sample.

Use one presentation clock for Shape, sampling and cue times. Zero is the container presentation
start. Runtime is the end of the presented video relative to that zero, not the selected audio
length. Neither raw `format.duration` nor subtracting `start_time` unconditionally establishes
that span (`[C-6]`). Treat an unknown runtime as an operational error.

Window starts are 6%, 18%, …, 90% of runtime. End each at the earliest of its start plus
`WindowLength`, the next start and the end of the video. Sample zero of the 16 kHz mono WAV
maps to the window start. Preserve samples from packets straddling the start. Fill only verified
leading and internal gaps, never seek loss or an EOF tail. Trim a decoded frame that overlaps its
predecessor by at most 1 ms plus one 16 kHz sample, the error of millisecond-rounded source
timestamps. Exclude a window whose timeline cannot be established, including any larger overlap. No source frames means no coverage, not silence. `Window.Length` is the output
sample count including verified gap fill divided by 16,000.

Pass only usable WAVs to `Detect`, once in window order. It returns one interval list per input,
empty for decoded silence. Intervals must be sorted, non-overlapping and half-open within the
decoded duration. `Sample` adds each window's media start and removes all scratch WAVs on return.
If no usable WAV remains, return no coverage without calling `Detect`. Detector failure or
cancellation returns an error, not partial speech. The checker knows no executable, model format
or detector configuration.

Run Shape before sampling. Both `Shape` and `Check` are pure. Use the first matching row:

| Input                                                           | Shape result              | Check                                 |
| --------------------------------------------------------------- | ------------------------- | ------------------------------------- |
| Zero bytes after stripping a full subtitle, or empty full input | `invalid/forced_shape`    | Return immediately                    |
| No complete SubRip document                                     | `inconclusive/not_subrip` | Return immediately                    |
| Parsed, runtime ≤ 0                                             | Operational error         | Return error                          |
| Sparse, full requested                                          | `invalid/forced_shape`    | Return immediately                    |
| Not sparse, forced requested                                    | `invalid/full_shape`      | Return immediately                    |
| Sparse, forced requested                                        | `passed`                  | Return immediately                    |
| Not sparse, full requested                                      | `passed` for shape only   | Apply `[CT-2]` to the supplied speech |

The caller samples lazily only for the last row. `Shape` returns the input bytes unchanged.
Import skips shape-invalid sidecars and stores no verdict on accepted files, including formats
Shape cannot classify. Runtime errors follow `docs/subtitles/subtitles.spec.md` `[C-2]`.
Provider payload validation precedes stripping.
Validate judges the library file as-is. The reason accompanies a checker blocklist event,
an `unverified_subtitle` issue or the `CheckSubtitle` response as applicable.

### [CT-2] Verdict lifecycle

Kind: invariant · Anchor: `app/backend/internal/core/subtitles/check/check.go#Check`, `app/backend/internal/core/subtitles/validation.go#Check`

```mermaid
stateDiagram-v2
  [*] --> trusted: discovery, import, translation, extraction or download check error
  [*] --> checked: provider pass or inconclusive
  trusted --> checked: Validate
  checked --> checked: Validate or review of an inconclusive row
  checked --> trusted: scan detects a changed file identity
```

`trusted` is `verdict IS NULL`. `checked` is `passed`, `invalid` or `inconclusive`. Shape-only
success does not certify timing. Scan and Validate compare the file with its stored identity
under `docs/subtitles/subtitles.spec.md` `[CT-1]`, `[C-5]`. Validate and Reject may store `invalid`; an invalid candidate
or shape-invalid torrent sidecar never reaches disk. The umbrella owns want and issue effects
(`docs/subtitles/subtitles.spec.md` `[KD-2]`, `[KD-8]`).

After a full subtitle passes Shape, use the first applicable rule:

| Condition                                                                                                    | Verdict and bytes                                                                                                                                                                                                                                                                                                         |
| ------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| No unique original-language stream                                                                           | `inconclusive/audio_stream`; original bytes                                                                                                                                                                                                                                                                               |
| Fewer than `MinWindows` informative windows, no fit, or margin below `MarginMin`                             | `inconclusive/weak_fit`; original bytes                                                                                                                                                                                                                                                                                   |
| At least `UncoveredMin` informative windows start at or after the greatest cue end mapped by the winning fit | `invalid/truncated`; original bytes                                                                                                                                                                                                                                                                                       |
| The largest absolute predicted offset at an informative midpoint is at most `SyncTolerance`                  | `passed`; repair only if that offset is at least `RepairMin`                                                                                                                                                                                                                                                              |
| Fit is constant (`ratio == 1`)                                                                               | Repair and fit the serialized repair once more against the same speech. Pass only if the new fit exists, meets `MarginMin` and its largest absolute predicted offset is at most `SyncTolerance`. Otherwise return `inconclusive/unconfirmed_repair`. Keep the serialized repair in either case. Never repair recursively. |
| Other fit                                                                                                    | Repair and return `inconclusive/drift`; no automatic check of the rewritten drift within this call.                                                                                                                                                                                                                       |

If the serialized repair cannot be reparsed with at least one positive-duration cue, return
`inconclusive/unconfirmed_repair` with `Repair == nil` and the original bytes. Every explicit Validate runs
on the current bytes. Its successful result replaces the stored verdict, including a `passed`
result after a previous drift repair. The previous verdict and repair history do not constrain
the new check. A check error does not replace the verdict (`[KD-7]`).

### [CT-3] Fit parameters

Kind: config · Anchor: `app/backend/internal/core/subtitles/check/fit.go#fitLines`

```go
// app/backend/internal/core/subtitles/check/fit.go
const (
	WindowCount       = 8
	WindowLength      = 40 * time.Second
	MinSpeechFraction = 0.08 // a window is informative from this share of speech
	MinWindows        = 3
	OffsetRange       = 150 * time.Second // c and each window's offset, both signs
	OffsetStep        = 100 * time.Millisecond
	RatioMin          = 0.94
	RatioMax          = 1.06
	RatioStep         = 0.0005
	DisagreeBy        = 2 * time.Second
	MarginMin         = 0.10
	SyncTolerance     = 1500 * time.Millisecond
	RepairMin         = 500 * time.Millisecond
	UncoveredMin      = 2
)
```

Use 100 ms bins anchored at each window's start. Count centers strictly before the decoded end.
At media bin center `b`, compare speech at `b` with cue activity at `b + shift`. A positive
shift means the subtitle is late. Use the union of half-open cue intervals for activity, not the
sum used by Shape. Keep centers outside the cue span as inactive, not missing. Use the normalized
binary Pearson correlation from the
[pinned Autoscan correlator](https://github.com/antoine-bouteiller/autoscan/blob/49ad6f7d12d3bce9a369f56c0437ae2bcd411011/src/features/subtitle_scan/services/subtitle_alignment.ts#L31-L115).
An informative window has a nonconstant speech mask and at least `MinSpeechFraction` active speech
bins. A constant cue mask scores zero.

```text
windowMidpoint = Window.Start + Window.Length / 2
predicted offset at media time t = c + (ratio − 1) × t
correlation shift = c + roundToNearestBinTiesToEven((ratio − 1) × windowMidpoint)
```

Fit over the inclusive grids above. Generate each ratio as `1 + k × RatioStep` for integer
`k` from −120 to +120. The constant fit is exactly `k = 0`. Reject a line if any informative
midpoint's correlation shift lies outside `OffsetRange`. Round the drift term before adding
`c`, using the integer grid to preserve exact half-bin ties. For `k = 1`, midpoints of 100 s and
300 s contribute 0 and 200 ms respectively. Score by mean correlation over informative windows,
including zero scores. Break ties by ascending ratio, then ascending signed `c`.
Margin is the winning score minus the best score of a rival whose predicted offset differs
by more than `DisagreeBy` at every informative midpoint. If there is
no eligible rival, use −1 **as the rival score**. Apply verdict thresholds to the predicted offsets,
not the binned correlation shifts. The constants come from `[C-1]`.

### [CT-4] Standalone Silero adapter

Kind: boundary · Anchor: `app/backend/internal/integrations/vad/vad.go#Detect`, `app/backend/internal/integrations/vad/native/main.cpp`, `app/backend/cmd/armadarr/main.go#speechDetector`, `flake.nix`

```text
armadarr-silero-vad --model "$ARMADARR_VAD_MODEL" -- speech.wav silence.wav
  stdout: [[[15904, 47381]], []]
```

- The NixOS module builds the C++ helper from `app/backend/internal/integrations/vad/native`
  against stock `pkgs.onnxruntime` and puts it on the service's `PATH`. It sets
  `ARMADARR_VAD_MODEL` to the store path of [Silero v5.1 `silero_vad.onnx`](https://raw.githubusercontent.com/snakers4/silero-vad/84768cefdf5a3852400e9d8237f7315d14b64a08/src/silero_vad/data/silero_vad.onnx),
  fetched with SHA-256 `2623a2953f6ff3d2c1e61740c6cdb7168133479b267dfef114a4a3cc5bdd788f`.
  The development shell supplies both as well. Outside Nix, set the same absolute model path
  and put the helper on `PATH`. Without either, the service still starts and reports timing
  checks as unavailable when they require speech. No network or Whisper weights are needed.
- Read RIFF chunks, not a fixed PCM byte offset. Input is signed 16-bit little-endian PCM, scaled
  by `1/32768`. One single-threaded CPU session handles the batch. For each WAV reset state and
  context. Feed 512 new samples with 64 samples of preceding context and zero-pad the final frame.
  Use the [pinned Silero framing](https://github.com/snakers4/silero-vad/blob/84768cefdf5a3852400e9d8237f7315d14b64a08/src/silero_vad/utils_vad.py#L46-L99).
- Follow the [pinned Silero segmenter](https://github.com/snakers4/silero-vad/blob/84768cefdf5a3852400e9d8237f7315d14b64a08/src/silero_vad/utils_vad.py#L298-L366).
  Evaluate at the starts of 512-sample frames. Open when `p >= 0.50`. The first frame with
  `p < 0.35` marks a tentative end. A later frame with `p < 0.35` at least 100 ms after that
  mark closes at the marked sample. A frame with `p >= 0.50` clears the mark. Other frames
  leave it unchanged. At EOF, close any open segment at the decoded sample count. Keep segments
  strictly longer than 250 ms before padding. Pad by up to 30 ms without leaving the decoded
  length. For a gap under 60 ms, pad each neighbor by `floor(gap_samples / 2)` samples.
- Stdout is JSON with one list of `[start, end)` integer sample indices per WAV. Convert to
  relative durations for `[CT-1]`. A missing executable or model, nonzero exit, malformed
  response, output count mismatch or invalid interval fails the whole batch (`[KD-7]`).

## Acceptance

- `[VC-1]` Produce `app/backend/internal/core/subtitles/check/testdata/audit_2026_12.txt` from
  the 234-track cohort in `[C-1]` with the packaged adapter. Include stable track IDs, versions,
  intervals, cue timings, the 140 in-sync IDs and an independent offset or explicit missing label
  per window. Identify the one excluded track and window. Omit cue text and audio. Compute
  residuals from the returned, reparsed SRT bytes, not the fit:
  - at least 110 of the 140 tracks labelled in sync are `passed`;
  - require a recorded reference for each counted window. Missing labels do not count as agreement;
  - no `passed` track is more than `SyncTolerance` from the reference at a labelled window,
    excluding only track `121`, zero-based window `7` (`[C-1]`);
  - the Fleabag S01E05 repair has magnitude 87.5 ± 0.5 s and moves the cues toward the
    independent reference, not away from it. The verdict is `passed`;
  - Suits S02E16 and S03E09 fit ratio 0.9965 ± 0.001, align within 1 s in at least 7 of 8
    windows and remain `inconclusive/drift`;
  - Desperate Housewives S01E04, S01E09, S01E15 and S01E20 are not `passed` by that call;
  - Suits S02E01 is `inconclusive/weak_fit`. — demonstrates `[SO-2]`
- `[VC-2]` For generated fixtures here and in `[VC-7]`, start with `x = 7`. Once per second from
  time zero, set `x = (1664525 × x + 1013904223) mod 2³²`. Its high bit marks that second as
  speech. Use a one-second cue per active second. Force the final reference second active in
  both speech and cues.

  On a 1,200 s video, test late constant offsets of 0.4 s, 0.5 s, 1.5 s and 5 s. The 0.4 s
  case passes without a rewrite. The other three pass with a repair. For an unconfirmed
  repair, use only two copies of the cues delayed by 140 and 200 s. The +140 s fit wins
  initially (margin ≈ 0.405). After repair the second copy is only 60 s late, inside the
  search range. The new margin is ≈ 0.014. Return `inconclusive/unconfirmed_repair` and the repaired bytes.
  A 1.0425 drift with `c = 0` repairs but stays `inconclusive/drift`. Assert independently
  calculated endpoints and preserved text. In the +5 s case add cues at `[1, 4)` and `[4, 6)` s.
  The first disappears and the second becomes `[0, 1)` s.
  Validate commits the repaired bytes and verdict with exactly one repair event. The stored
  device and inode match the installed repair, not the file it replaced. A scan keeps the verdict.
  — demonstrates `[SO-2]`

- `[VC-3]` For a 60 s runtime, assert the following results. Only the final full case samples
  speech. Include overlapping cues in that case with 9 s summed duration but less than 9 s
  of union coverage.

  | Cues | Summed duration | Full                   | Forced               |
  | ---- | --------------- | ---------------------- | -------------------- |
  | 2    | 10 s            | `invalid/forced_shape` | `passed`             |
  | 3    | 8.999 s         | `invalid/forced_shape` | `passed`             |
  | 3    | 9 s             | Continue to timing     | `invalid/full_shape` |

  Zero bytes after stripping a full file give `invalid/forced_shape`. A library file with one
  valid cue and a broken final block gives `inconclusive/not_subrip`. Valid SubRip with zero
  or negative runtime returns an error. None calls the sampler. — demonstrates `[SO-2]`

- `[VC-4]` Pause Validate after reading both inputs. In separate runs, replace the subtitle or
  video with another inode of the same size and mtime, change the title's original-language
  override, change cue text in place while restoring size and mtime, or cancel before publication.
  Neither path is rewritten by Validate. The row verdict and stat, history and both issue sources
  stay unchanged. Inject a catalog commit failure after repair install and assert recovery
  restores the original bytes and row. — demonstrates `[SO-2]`
- `[VC-5]` With networking disabled, the packaged adapter detects the known intervals within
  0.3 s on the [generated Autoscan fixture](https://github.com/antoine-bouteiller/autoscan/tree/49ad6f7d12d3bce9a369f56c0437ae2bcd411011/tests/fixtures/speech).
  Exercise a WAV with an extra RIFF chunk and a partial final frame. In a batch, silence returns
  an empty list at its position. A speech window run alone and after a window ending in speech
  returns identical intervals. Replay synthetic frame probabilities with exact sample assertions:
  a tentative end survives a gray-zone frame but clears on renewed speech, and an open segment
  closes at the actual sample count at EOF. Discard an EOF segment of exactly 4,000 samples.
  Retain one of 4,001 samples and close it at the actual end, not the padded frame boundary.
  Test padding separately with a 513-sample gap: give each neighbor 256 samples and leave one
  uncovered. Frame-aligned segment boundaries cannot generate this odd gap.
  An adapter response with the wrong list count or an unsorted, overlapping or out-of-bounds
  interval fails the whole batch. — demonstrates `[SO-1]`
- `[VC-6]` With a detector double, assert one batch, the WAV order and the exact absolute
  offsets of distinct first and last intervals. Inspect PCM from an actual FFmpeg decode of a
  12 s video with a silent audio stream, then a tagged original-language stream. At presentation
  starts of 0 and 10 s, require 12 s runtime in both Matroska and MOV. In the Matroska fixture,
  place nonzero 16 kHz PCM at media times `[4, 6)` and `[8, 10)` s.

  | Crop (s)                                                 | Required observation                                                 |
  | -------------------------------------------------------- | -------------------------------------------------------------------- |
  | `[2, 5)`                                                 | Signal starts at sample 32,000 or window excluded                    |
  | `[5, 9.5)`                                               | Signal resumes at sample 48,000 or window excluded                   |
  | `[7, 7.5)` or `[10, 11)`                                 | No source frames, no detector input                                  |
  | `[9.5, 11)`                                              | 8,000 samples, no padded tail                                        |
  | `[4.52, 4.72)` with 1,024-sample packets starting at 4 s | All 3,200 samples match a continuous decode, including the first 896 |

  An AAC MP4 whose 48 kHz timestamps are rounded to 1 ms yields every sample of a 2 s crop.
  Rounding them to 10 ms excludes the window.

  Two original-language tracks cause no decode and produce `inconclusive/audio_stream`.
  No coverage from a uniquely matched track produces `inconclusive/weak_fit` without a detector
  call. A short video where nominal windows overlap never counts a sample twice. Detector failure
  or cancellation yields no partial result or scratch files. — demonstrates `[SO-1]`, `[SO-2]`

- `[VC-7]` Use the 600 s speech fixture of `[VC-2]`. Generate cues through 555 s, forcing
  second 554 active in both masks. Move the cues 90 s early and omit those ending by zero.
  The last two windows start at 468 and 540 s, after the raw end (465 s) but before the
  corrected end (555 s). Expect `c = −90 s`, ratio 1, a repair and `passed`. Repeat with the
  last active cue ending at 460 s before shifting, keeping speech in the last two windows.
  The two constant-fit margins are approximately 0.638 and 0.465 respectively.
  Expect `invalid/truncated` without a repair in the second case. With ambiguous
  timing instead, expect `inconclusive/weak_fit` and the original bytes.
  — demonstrates `[SO-2]`

- `[VC-8]` With a scripted checker, the first Validate returns `inconclusive/drift`, writes the repair and reports an
  unverified issue. The second Validate reads those persisted bytes. When its checker returns
  `passed` without a repair, it stores `passed`, clears the issue and leaves the bytes and repair
  history unchanged. When the second check errors instead, the original verdict and issue remain.
  — demonstrates `[SO-3]`

## Caveats

- `[C-1]` The 2026-12-14 `subtitle-audit` manifest `lists/en_dirs.txt` identifies 184 English
  tracks numbered 1–188 except 7, 29, 61 and 71, followed by 50 passed controls `p1`–`p50`.
  Autoscan's November corpus (45 videos, 22 audited in-sync English tracks) is not this cohort.
  Regenerating `results/align-all.json` from the saved Whisper `small.en` word timestamps
  reproduced the window labels for all 234 tracks.

  | Reference        | Reproduction rule                                                                                                                                                     |
  | ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
  | Labelled window  | At least 10 matching words and a peak-to-runner-up ratio ≥ 1.5. Keep 1,570 of 1,872 offsets before exclusions.                                                        |
  | In-sync track    | At least three labelled windows, every absolute offset ≤ 1 s. This gives 95 original cases and 45 controls.                                                           |
  | Single exclusion | Slow Horses S05E01, track `121`, window `7` at `[2435.7024, 2475.7024)` s. The −83.6 s label matched audio description to unrelated cues. Keep the other five labels. |

  At `MarginMin = 0.10`, the whisper.cpp Silero prototype classified 114 of 140 in-sync tracks
  as passing. Its only apparent false pass above 1.5 s was the excluded label. At 0.08 it also
  passed Point Break, 4.8 s off in one window. The prototype scores fits, not reparsed repairs.
  On Suits S03E09 (`144`), it aligned only 6 of 8 windows within 1 s. The local ONNX Runtime
  1.27.1 prototype aligned 8 of 8 on that track and 7 of 8 on S02E16 (`137`). Neither result
  qualifies the packaged adapter.

- `[C-2]` Decoding the eight windows took about 3 s per video on the server. The fit took about
  25 ms per track. The check runs inline, so both costs add to search and Validate latency.
- `[C-3]` In this audit the speech-only fit did not resolve jumps at cuts (Suits S06E12 and
  S04E04) or establish why the subtitle for the wrong episode did not fit (Suits S02E01). An
  `inconclusive` result goes to the operator (`docs/subtitles/subtitles.spec.md` `[KD-8]`). Matching
  Whisper's words with the cue text can supply evidence in these cases, but `[C-1]` shows that
  word alignment can also match unrelated audio description. A future second stage must test
  abstention as well as offset recovery.
- `[C-4]` Document `armadarr-silero-vad` and `ARMADARR_VAD_MODEL` beside `ffmpeg` and `ffprobe`
  in `README.md` for deployments outside NixOS. The closure estimates use the pinned `flake.lock`
  on x86_64 Linux, excluding the model and the baseline FFmpeg closure. They do not measure
  incremental size against the full service or predict Apple M5 timings.
- ~~`[C-5]` Linux qualification and target CPU timing are prerequisites for activation.~~
- `[C-5.1]` The packaged Darwin arm64 replay passed 112 of the 140 in-sync tracks. None of
  the 852 scored windows on passing tracks exceeded 1.5 s. The deployment check is to run
  `[VC-5]` and the real decode cases of `[VC-6]` offline on x86_64 Linux, record the packaged
  FFmpeg version and measure batch latency including startup on the target i5-8600K.
  When replaying `[VC-1]` with new intervals, check the reference labels before scoring: in manifest
  order, emit one tab-separated row per window with track ID, zero-based window index, recorded
  `at` in seconds and signed `off` in integer milliseconds. Use `-` for both missing fields.
  Include the excluded label here. The 1,872 LF-terminated rows have SHA-256
  `d761d1fd2226ff2a11214880704dd408740d4dc410ceaa036f504acb0bee813d`.
- `[C-6]` On macOS arm64 with FFmpeg 9.0.2, identical video frames spanning `[10, 22)` s
  yielded `format.duration` of 22 s in Matroska and 12 s in MOV. Input `-ss 4.52` followed by
  timestamp-based gap filling replaced the first 896 samples of `[VC-6]`'s in-stream crop with
  zeros. The WAV still held 3,200 samples. Plain seeking also collapsed a 2 s internal gap.
  The [FFmpeg seek docs](https://github.com/FFmpeg/FFmpeg/blob/n9.0.2/doc/ffmpeg.texi#L849-L859)
  do not guarantee WAV timestamp mapping. Run `[VC-6]` on the deployed build.

- `[C-7]` A fresh Validate can pass after a drift repair even if an undetected timing jump
  remains. The current verdict is authoritative, but it is not a dialogue-level guarantee.
