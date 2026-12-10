package profiles

import (
	"maps"
	"slices"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

func encodeSummary(summary core.Summary) *pb.QualityProfileSummary {
	return &pb.QualityProfileSummary{
		Id: summary.ID, TrashId: summary.TrashID, Name: summary.Name,
		TitleCount: uint64(summary.TitleCount), //nolint:gosec // SQL count is non-negative
	}
}

func encodeProfile(profile core.QualityProfile) *pb.QualityProfile {
	kind := pb.ProfileMediaKind_PROFILE_MEDIA_KIND_MOVIE
	if profile.MediaKind == parser.MediaSeries {
		kind = pb.ProfileMediaKind_PROFILE_MEDIA_KIND_SERIES
	}
	result := &pb.QualityProfile{
		Summary: encodeSummary(profile.Summary), MediaKind: kind, Cutoff: profile.Cutoff, UpgradeAllowed: profile.UpgradeAllowed,
		MinFormatScore: profile.MinFormatScore, CutoffFormatScore: profile.CutoffFormatScore,
		MinUpgradeFormatScore: profile.MinUpgradeFormatScore,
	}
	for _, item := range profile.Items {
		result.Items = append(result.Items, &pb.QualityProfileItem{Name: item.Name, Allowed: item.Allowed, Qualities: item.Items})
	}
	for _, format := range profile.Formats {
		result.Formats = append(result.Formats, &pb.ScoredCustomFormat{TrashId: format.TrashID, Name: format.Name, Score: format.Score})
	}
	return result
}

func encodeGuide(kind core.KindIndex) *pb.GuideKind {
	result := &pb.GuideKind{
		Profiles: encodeEntries(kind.Profiles), Formats: encodeEntries(kind.Formats),
		Naming: make(map[string]*pb.GuideNamingSlot, len(kind.Naming)),
	}
	for slot, templates := range kind.Naming {
		result.Naming[slot] = &pb.GuideNamingSlot{Templates: templates}
	}
	for _, id := range slices.Sorted(maps.Keys(kind.Groups)) {
		group := kind.Groups[id]
		entry := &pb.GuideGroup{
			Entry:   &pb.GuideEntry{TrashId: id, Name: group.Name, Description: group.Description},
			Default: group.Default, ProfileIds: group.Profiles,
		}
		for _, format := range group.Formats {
			entry.Formats = append(entry.Formats, &pb.GuideGroupFormat{TrashId: format.ID, Required: format.Required, Default: format.Default})
		}
		result.Groups = append(result.Groups, entry)
	}
	for _, presetType := range slices.Sorted(maps.Keys(kind.Presets)) {
		preset := kind.Presets[presetType]
		entry := &pb.GuidePreset{Entry: &pb.GuideEntry{TrashId: preset.ID, Name: preset.Type}, Type: preset.Type}
		for _, quality := range preset.Qualities {
			entry.Qualities = append(entry.Qualities, &pb.GuideQualitySize{Name: quality.Name, Min: quality.Min, Preferred: quality.Preferred, Max: quality.Max})
		}
		result.Presets = append(result.Presets, entry)
	}
	return result
}

func encodeEntries(entries map[string]core.GuideEntry) []*pb.GuideEntry {
	result := make([]*pb.GuideEntry, 0, len(entries))
	for _, id := range slices.Sorted(maps.Keys(entries)) {
		entry := entries[id]
		result = append(result, &pb.GuideEntry{TrashId: id, Name: entry.Name, Description: entry.Description})
	}
	return result
}

func encodeSelection(selection core.KindSelection) *pb.ProfileKindSelection {
	groups := selection.CustomFormatGroups
	naming := selection.MediaNaming
	result := &pb.ProfileKindSelection{
		CustomFormatGroups: &pb.SelectedFormatGroups{Skip: groups.Skip},
		MediaNaming:        &pb.SelectedMediaNaming{Movie: naming.Movie, Season: naming.Season},
	}
	if naming.Episodes != (core.SelectedEpisodeNaming{}) {
		result.MediaNaming.Episodes = &pb.SelectedEpisodeNaming{
			Standard: naming.Episodes.Standard, Daily: naming.Episodes.Daily, Anime: naming.Episodes.Anime,
		}
	}
	for _, profile := range selection.QualityProfiles {
		result.QualityProfiles = append(result.QualityProfiles, &pb.SelectedQualityProfile{
			TrashId: profile.TrashID, MinFormatScore: profile.MinFormatScore, CutoffFormatScore: profile.CutoffFormatScore,
			MinUpgradeFormatScore: profile.MinUpgradeFormatScore, UpgradeAllowed: profile.UpgradeAllowed,
		})
	}
	for _, group := range groups.Add {
		result.CustomFormatGroups.Add = append(result.CustomFormatGroups.Add, &pb.AddedFormatGroup{
			TrashId: group.TrashID, Select: group.Select, Exclude: group.Exclude, SelectAll: group.SelectAll,
		})
	}
	if definition := selection.QualityDefinition; definition != nil {
		result.QualityDefinition = &pb.SelectedQualityDefinition{Type: definition.Type, PreferredRatio: definition.PreferredRatio}
		for _, quality := range definition.Qualities {
			result.QualityDefinition.Qualities = append(result.QualityDefinition.Qualities, &pb.QualitySizeOverride{
				Name: quality.Name, Min: quality.Min, Preferred: encodeLimit(quality.Preferred), Max: encodeLimit(quality.Max),
			})
		}
	}
	return result
}

func decodeSelection(selection *pb.ProfileKindSelection) core.KindSelection {
	groups := selection.GetCustomFormatGroups()
	naming := selection.GetMediaNaming()
	episodes := naming.GetEpisodes()
	result := core.KindSelection{
		CustomFormatGroups: core.SelectedGroups{Skip: groups.GetSkip()},
		MediaNaming: core.SelectedMediaNaming{
			Movie: naming.GetMovie(), Season: naming.GetSeason(),
			Episodes: core.SelectedEpisodeNaming{Standard: episodes.GetStandard(), Daily: episodes.GetDaily(), Anime: episodes.GetAnime()},
		},
	}
	for _, profile := range selection.GetQualityProfiles() {
		result.QualityProfiles = append(result.QualityProfiles, core.SelectedProfile{
			TrashID: profile.GetTrashId(), MinFormatScore: profile.MinFormatScore, CutoffFormatScore: profile.CutoffFormatScore,
			MinUpgradeFormatScore: profile.MinUpgradeFormatScore, UpgradeAllowed: profile.UpgradeAllowed,
		})
	}
	for _, group := range groups.GetAdd() {
		result.CustomFormatGroups.Add = append(result.CustomFormatGroups.Add, core.AddedGroup{
			TrashID: group.GetTrashId(), Select: group.GetSelect(), Exclude: group.GetExclude(), SelectAll: group.GetSelectAll(),
		})
	}
	if definition := selection.GetQualityDefinition(); definition != nil {
		result.QualityDefinition = &core.SelectedDefinition{Type: definition.GetType(), PreferredRatio: definition.PreferredRatio}
		for _, quality := range definition.GetQualities() {
			result.QualityDefinition.Qualities = append(result.QualityDefinition.Qualities, core.SizeOverride{
				Name: quality.GetName(), Min: quality.Min, Preferred: decodeLimit(quality.GetPreferred()), Max: decodeLimit(quality.GetMax()),
			})
		}
	}
	return result
}

func encodeLimit(limit *core.Limit) *pb.QualitySizeLimit {
	switch {
	case limit == nil:
		return nil
	case limit.Unlimited:
		return &pb.QualitySizeLimit{Limit: &pb.QualitySizeLimit_Unlimited{Unlimited: &pb.UnlimitedQualitySize{}}}
	default:
		return &pb.QualitySizeLimit{Limit: &pb.QualitySizeLimit_Value{Value: limit.Value}}
	}
}

func decodeLimit(limit *pb.QualitySizeLimit) *core.Limit {
	switch value := limit.GetLimit().(type) {
	case *pb.QualitySizeLimit_Unlimited:
		return &core.Limit{Unlimited: true}
	case *pb.QualitySizeLimit_Value:
		return &core.Limit{Value: value.Value}
	default:
		return nil
	}
}
