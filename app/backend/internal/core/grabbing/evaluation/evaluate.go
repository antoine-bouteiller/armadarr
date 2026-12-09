package evaluation

import (
	"math"
	"slices"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

// ExistingFile holds the persisted identity and score inputs of an existing file.
type ExistingFile struct {
	ID    int32
	Facts Facts
}

// Episode is one exactly covered catalog episode, selected or not.
type Episode struct {
	ID             int32
	AiredAt        *time.Time
	RuntimeMinutes *int32
	File           *ExistingFile
	Reserved       bool
}

// Input is the caller's resolved evaluation context, not a search target to match against.
type Input struct {
	Facts            Facts
	Now              time.Time
	OriginalLanguage string
	RuntimeMinutes   *int32 // movie runtime or series default
	Episodes         []Episode
	File             *ExistingFile // movie file
	Reserved         bool          // movie reserved by a download awaiting import
	Blocklisted      bool
}

// Verdict keeps the score and ladder position even when other eligibility checks reject the offer.
type Verdict struct {
	Score             Score
	QualityAllowed    bool
	Rank              int
	PreferredDistance *float64 // total MiB from the runtime-adjusted preference; nil if unknown
	Reasons           []Reason
}

// Eligible reports whether this verdict can be considered for automatic selection.
func (verdict Verdict) Eligible() bool {
	return verdict.Score.Known && verdict.QualityAllowed && len(verdict.Reasons) == 0
}

// Reason is a failed eligibility check with a covered episode or file ID when applicable.
type Reason struct {
	Code              ReasonCode
	EpisodeID, FileID int32
}

// ReasonCode identifies a rejection independently of presentation or transport.
type ReasonCode string

// Eligibility rejection codes.
const (
	ReasonQualityNotAllowed ReasonCode = "quality_not_allowed"
	ReasonScoreUnknown      ReasonCode = "score_unknown"
	ReasonScoreBelowMinimum ReasonCode = "score_below_minimum"
	ReasonNotOriginalAudio  ReasonCode = "not_original_audio"
	ReasonUnaired           ReasonCode = "unaired"
	ReasonBlocklisted       ReasonCode = "blocklisted"
	ReasonReserved          ReasonCode = "reserved"
	ReasonRuntimeUnknown    ReasonCode = "runtime_unknown"
	ReasonSizeTooSmall      ReasonCode = "size_too_small"
	ReasonSizeTooLarge      ReasonCode = "size_too_large"
	ReasonNotUpgrade        ReasonCode = "not_upgrade"
)

// Evaluate combines profile scoring, eligibility checks and existing-file comparisons.
func (p *Profile) Evaluate(input Input) Verdict {
	quality := p.qualities[input.Facts.Quality.Name]
	verdict := Verdict{Score: p.Score(input.Facts, input.OriginalLanguage), QualityAllowed: quality.allowed, Rank: quality.rank}
	if !verdict.QualityAllowed {
		verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonQualityNotAllowed})
	}
	switch {
	case !verdict.Score.Known:
		verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonScoreUnknown})
	case verdict.Score.Value < int64(p.minScore):
		verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonScoreBelowMinimum})
	}
	if input.Facts.Parsed && !slices.Contains(input.Facts.Languages, input.OriginalLanguage) {
		verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonNotOriginalAudio})
	}
	if input.Blocklisted {
		verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonBlocklisted})
	}
	if p.kind == parser.MediaSeries {
		for _, episode := range input.Episodes {
			if episode.AiredAt == nil || episode.AiredAt.After(input.Now) {
				verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonUnaired, EpisodeID: episode.ID})
			}
			if episode.Reserved {
				verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonReserved, EpisodeID: episode.ID})
			}
		}
	} else if input.Reserved {
		verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonReserved})
	}
	p.checkSize(input, &verdict)
	p.checkFiles(input, &verdict)
	return verdict
}

func (p *Profile) checkFiles(input Input, verdict *Verdict) {
	seen := make(map[int32]bool)
	check := func(file *ExistingFile) {
		if file == nil || seen[file.ID] {
			return
		}
		seen[file.ID] = true
		oldScore := p.Score(file.Facts, input.OriginalLanguage)
		for _, issue := range oldScore.Issues {
			issue.FileID = file.ID
			verdict.Score.Issues = append(verdict.Score.Issues, issue)
		}
		if !p.isUpgrade(input.Facts, verdict.Score, file.Facts, oldScore) {
			verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonNotUpgrade, FileID: file.ID})
		}
	}
	if p.kind == parser.MediaMovie {
		check(input.File)
	} else {
		for _, episode := range input.Episodes {
			check(episode.File)
		}
	}
}

func (p *Profile) isUpgrade(newFacts Facts, newScore Score, oldFacts Facts, oldScore Score) bool {
	newRank := p.qualities[newFacts.Quality.Name].rank
	oldRank := p.qualities[oldFacts.Quality.Name].rank
	// An unlisted existing quality has no position to compare on this profile's ladder.
	if !p.upgrades || oldRank == 0 || newRank < oldRank {
		return false
	}
	if newRank > oldRank {
		return oldRank < p.cutoffRank
	}
	if newFacts.Quality.Name == oldFacts.Quality.Name {
		// Compare Version: the catalog stores no Real component of the revision.
		if newFacts.Quality.Version != oldFacts.Quality.Version {
			return newFacts.Quality.Version > oldFacts.Quality.Version
		}
	}
	return newScore.Known && oldScore.Known && oldScore.Value < int64(p.cutoffScore) &&
		newScore.Value-oldScore.Value >= int64(max(1, p.minUpgradeFormatScore))
}

func (p *Profile) checkSize(input Input, verdict *Verdict) {
	definition, ok := p.sizes[input.Facts.Quality.Name]
	if !ok || input.Facts.SizeBytes <= 0 {
		return
	}
	minutes := p.runtime(input)
	if minutes <= 0 {
		verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonRuntimeUnknown})
		return
	}
	mib := float64(input.Facts.SizeBytes) / (1 << 20)
	rate := mib / float64(minutes)
	switch {
	case rate < definition.min:
		verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonSizeTooSmall})
	case definition.max != nil && rate > *definition.max:
		verdict.Reasons = append(verdict.Reasons, Reason{Code: ReasonSizeTooLarge})
	}
	if definition.preferred != nil {
		distance := math.Abs(mib - *definition.preferred*float64(minutes))
		verdict.PreferredDistance = &distance
	}
}

func (p *Profile) runtime(input Input) int64 {
	fallback := input.RuntimeMinutes
	if p.kind == parser.MediaMovie {
		if fallback == nil {
			return 110
		}
		return int64(*fallback)
	}
	var minutes int64
	for _, episode := range input.Episodes {
		runtime := episode.RuntimeMinutes
		if runtime == nil {
			runtime = fallback
		}
		if runtime == nil || *runtime <= 0 {
			return 0
		}
		minutes += int64(*runtime)
	}
	return minutes
}
