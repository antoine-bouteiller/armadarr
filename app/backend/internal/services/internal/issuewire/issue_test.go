package issuewire_test

import (
	"encoding/json"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/internal/issuewire"
)

func TestEncodeIncludesIssueParams(t *testing.T) {
	issue := &tasks.StoredIssue{Issue: tasks.Issue{
		Subject: "/mnt/usb/movies", Reason: "root_folder_unreadable",
		Params: map[string]string{"error": "permission denied"},
	}}
	encoded := issuewire.Encode(issue)
	if encoded.GetSubject() != issue.Subject || encoded.GetReason() != string(issue.Reason) || !maps.Equal(encoded.GetParams(), issue.Params) {
		t.Fatalf("encoded issue = %v, want the original subject, reason and params", encoded)
	}
}

func TestReportedIssuesHaveMessages(t *testing.T) {
	data, err := os.ReadFile("../../../../../frontend/messages/en.json")
	if err != nil {
		t.Fatal(err)
	}
	var messages map[string]json.RawMessage
	if err := json.Unmarshal(data, &messages); err != nil {
		t.Fatal(err)
	}
	// The database enums define sources and reasons independently. List reachable pairs by owner.
	for source, reasons := range map[string]string{
		"downloads.activity":      "ambiguous_download pending_removal pending_removal_with_episodes",
		"downloads.import":        "ambiguous import_failed import_file_failed multi_episode_file not_an_upgrade transcode_failed unmatched_file",
		"downloads.poller":        "client_misconfigured client_unreachable",
		"grabbing.search_missing": "release_pattern_timeout unexpected_error",
		"indexers.calls":          "indexer_failing indexer_misconfigured",
		"indexers.prune":          "unexpected_error",
		"library.refresh":         "episode_number_conflict metadata_unavailable no_tvdb_id tmdb_not_found tvdb_not_found unexpected_error unsupported_language",
		"library.remove_season":   "season_delete_failed",
		"library.scan":            "ambiguous duplicate folder_unreadable metadata_unavailable no_quality_profile no_tvdb_id parse_timeout probe_failed publication_recovery_blocked root_folder_empty root_folder_unreadable title_folder_missing tvdb_id_duplicate tvdb_not_found unexpected_error unexpected_file unmatched_file unmatched_folder unsupported_language",
		"profiles.sync":           "duplicate_custom_format_name group_not_applicable guide_unavailable invalid_format_specifications invalid_guide_profile invalid_pattern missing_pattern naming_key_missing profile_in_use quality_size_out_of_order required_format_excluded trash_reference_mismatch unexpected_error unknown_trash_id write_failed",
		"rss.sync":                "unexpected_error",
		"transcoding.library":     "transcode_failed unexpected_error",
	} {
		for _, reason := range strings.Fields(reasons) {
			key := "issue_" + strings.ReplaceAll(source, ".", "_") + "_" + reason
			if _, ok := messages[key]; !ok {
				t.Errorf("no English message for %s/%s (want %s)", source, reason, key)
			}
		}
	}
}
