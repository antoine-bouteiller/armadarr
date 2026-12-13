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
	issue := tasks.StoredIssue{
		Source: "downloads.activity",
		Issue: tasks.Issue{
			Subject: "Release [Group]",
			Reason:  "ambiguous_download",
			Params:  map[string]string{"release": "A_B", "client": "Client & Co"},
		},
		FirstSeenAt: firstSeen,
	}
	now := firstSeen.Add(8*24*time.Hour + 23*time.Hour)
	for _, test := range []struct {
		name       string
		notifiedAt *time.Time
		wantHeader string
	}{
		{"first message", nil, "⚠️ downloads.activity · ambiguous_download"},
		{"reminder uses whole days since first seen", &notified, "⏰ Still open after 8 days · downloads.activity · ambiguous_download"},
	} {
		t.Run(test.name, func(t *testing.T) {
			issue.NotifiedAt = test.notifiedAt
			want := test.wantHeader + "\nRelease [Group]\nclient: Client & Co\nrelease: A_B"
			if got := issueMessage(issue, now); got != want {
				t.Errorf("message = %q, want %q", got, want)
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
	const header = "⚠️ downloads.activity · ambiguous_download\n"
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
			issue := tasks.StoredIssue{Source: "downloads.activity", Issue: tasks.Issue{
				Reason: "ambiguous_download", Subject: test.subject,
			}}
			if got, want := issueMessage(issue, time.Time{}), header+test.want; got != want {
				t.Errorf("message did not preserve the expected prefix and tail; got %d bytes, want %d", len(got), len(want))
			}
		})
	}
}
