package importing

import (
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestImportIssueOnlyShowsFileAndTranscodeErrors(t *testing.T) {
	storeErr := errors.New("query failed on database.internal")
	pathErr := &os.PathError{Op: "open", Path: "film.mkv", Err: os.ErrPermission}
	linkErr := &os.LinkError{Op: "link", Old: "film.mkv", New: "film.mp4", Err: os.ErrPermission}
	transcodeErr := errors.New("invalid video")
	for _, tc := range []struct {
		name       string
		reason     tasks.IssueReason
		err        error
		wantReason tasks.IssueReason
		wantError  string
	}{
		{"unclassified", activity.ImportFailed, fmt.Errorf("read title: %w", storeErr), activity.ImportFailed, ""},
		{"path error alongside store error", activity.ImportFailed, errors.Join(storeErr, pathErr), activity.ImportFileFailed, pathErr.Error()},
		{"link error", activity.ImportFailed, fmt.Errorf("stage: %w", linkErr), activity.ImportFileFailed, linkErr.Error()},
		{"transcode error", activity.ImportTranscodeFailed, transcodeErr, activity.ImportTranscodeFailed, transcodeErr.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issue := importIssue("film.mkv", tc.reason, tc.err)
			if got, ok := issue.Params["error"]; issue.Reason != tc.wantReason || got != tc.wantError || ok != (tc.wantError != "") {
				t.Fatalf("issue = %+v, want reason %s and error %q (absent when empty)", issue, tc.wantReason, tc.wantError)
			}
		})
	}
}
