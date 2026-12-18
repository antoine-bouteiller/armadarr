package notifications

import (
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/notifications/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestIssueMessage(t *testing.T) {
	firstSeen := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	notified := firstSeen.Add(3 * 24 * time.Hour)
	now := firstSeen.Add(8*24*time.Hour + 23*time.Hour)
	for _, test := range []struct {
		name       string
		issue      tasks.StoredIssue
		title      string
		notifiedAt *time.Time
		want       string
	}{
		{
			name:  "a title replaces the subject",
			issue: tasks.StoredIssue{Source: "transcoding.library", Issue: tasks.Issue{Subject: "/tv/Show/Season 01/Show.S01E02.mkv", Reason: "transcode_failed", Params: map[string]string{"error": "boom"}}},
			title: "Show (2024) S01E02",
			want:  "⚠️ Library transcoding · Could not transcode the video: boom\nShow (2024) S01E02",
		},
		{
			name:  "first message is in English and names the subject",
			issue: tasks.StoredIssue{Source: "indexers.calls", Issue: tasks.Issue{Subject: "YggReborn", Reason: "indexer_failing", Params: map[string]string{"failure": "blocked"}}},
			want:  "⚠️ Indexers · Indexer failed: request blocked.\nYggReborn",
		},
		{
			name:  "unmatched selector value uses the fallback variant",
			issue: tasks.StoredIssue{Source: "indexers.calls", Issue: tasks.Issue{Subject: "YggReborn", Reason: "indexer_failing", Params: map[string]string{"failure": "other"}}},
			want:  "⚠️ Indexers · Indexer failed.\nYggReborn",
		},
		{
			name:  "params fill placeholders",
			issue: tasks.StoredIssue{Source: "downloads.poller", Issue: tasks.Issue{Subject: "7", Reason: "client_unreachable", Params: map[string]string{"name": "seedbox", "error": "timeout"}}},
			want:  "⚠️ Download clients · seedbox is unreachable: timeout\n7",
		},
		{
			name:       "reminder uses whole days since first seen",
			issue:      tasks.StoredIssue{Source: "indexers.calls", Issue: tasks.Issue{Subject: "YggReborn", Reason: "indexer_failing", Params: map[string]string{"failure": "blocked"}}},
			notifiedAt: &notified,
			want:       "⏰ Still open after 8 days · Indexers · Indexer failed: request blocked.\nYggReborn",
		},
		{
			name:  "missing subtitle names the language",
			issue: tasks.StoredIssue{Source: "subtitles.search", Issue: tasks.Issue{Subject: "/movies/Movie/Movie.mkv", Reason: "missing_subtitle", Params: map[string]string{"language": "fr", "alert": "true"}}},
			want:  "⚠️ Subtitle search · No fr subtitle found for this video.\n/movies/Movie/Movie.mkv",
		},
		{
			name:  "unverified subtitle needs review",
			issue: tasks.StoredIssue{Source: "subtitles.check", Issue: tasks.Issue{Subject: "/movies/Movie/Movie.fr.srt", Reason: "unverified_subtitle", Params: map[string]string{"language": "fr", "reason": ""}}},
			want:  "⚠️ Subtitle checks · The fr subtitle could not be verified and needs review.\n/movies/Movie/Movie.fr.srt",
		},
		{
			name:  "provider failure selects its wording",
			issue: tasks.StoredIssue{Source: "subtitles.providers", Issue: tasks.Issue{Subject: "3", Reason: "subtitle_provider_failing", Params: map[string]string{"name": "OpenSubtitles", "failure": "quota_exceeded"}}},
			want:  "⚠️ Subtitle providers · OpenSubtitles failed: download quota exceeded.\n3",
		},
		{
			name:  "provider misconfiguration names the account",
			issue: tasks.StoredIssue{Source: "subtitles.providers", Issue: tasks.Issue{Subject: "3", Reason: "subtitle_provider_misconfigured", Params: map[string]string{"name": "OpenSubtitles", "failure": "unauthorized"}}},
			want:  "⚠️ Subtitle providers · OpenSubtitles configuration failed: access denied.\n3",
		},
		{
			name:  "unknown source and reason keep the source name and an unknown text",
			issue: tasks.StoredIssue{Source: "nowhere.job", Issue: tasks.Issue{Subject: "thing", Reason: "gone"}},
			want:  "⚠️ nowhere.job · Details for this issue are unavailable.\nthing",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.issue.FirstSeenAt = firstSeen
			test.issue.NotifiedAt = test.notifiedAt
			if got := issueMessage(test.issue, test.title, now); got != test.want {
				t.Errorf("message = %q, want %q", got, test.want)
			}
		})
	}
}

func TestHistoryMessageTruncates(t *testing.T) {
	const header = "✅ Imported Movie\n"
	group := historyGroup{
		event: sqlc.HistoryEventImported, title: "Movie", sourceTitle: strings.Repeat("x", 4096),
	}
	want := header + strings.Repeat("x", 4095-len([]rune(header))) + "…"
	if got := group.message(); got != want {
		t.Errorf("message did not preserve the expected prefix and ellipsis; got %d bytes, want %d", len(got), len(want))
	}
}

func TestIssueMessageTruncatesAtUTF16Boundary(t *testing.T) {
	const header = "⚠️ Indexers · Indexer failed.\n"
	// The header is all BMP characters; the emoji in each tail costs two units.
	prefix := strings.Repeat("a", 4094-len([]rune(header)))
	for _, test := range []struct {
		name    string
		subject string
		want    string
	}{
		{"4096 units unchanged", prefix + "🐋", prefix + "🐋"},
		{"overflow before supplementary character", prefix + "🐋z", prefix + "…"},
		{"supplementary character fits before ellipsis", prefix[:len(prefix)-1] + "🐋zz", prefix[:len(prefix)-1] + "🐋…"},
	} {
		t.Run(test.name, func(t *testing.T) {
			issue := tasks.StoredIssue{Source: "indexers.calls", Issue: tasks.Issue{
				Reason: "indexer_failing", Subject: test.subject,
			}}
			if got, want := issueMessage(issue, "", time.Time{}), header+test.want; got != want {
				t.Errorf("message did not preserve the expected prefix and tail; got %d bytes, want %d", len(got), len(want))
			}
		})
	}
}
