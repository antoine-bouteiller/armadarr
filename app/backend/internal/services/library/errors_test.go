package library

import (
	"maps"
	"testing"

	"connectrpc.com/connect/v2"

	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

func TestEpisodeNumberConflictUsesCamelCaseParams(t *testing.T) {
	conflict := &core.EpisodeNumberConflict{SeasonNumber: 1, EpisodeNumber: 4, RetainedTVDBID: 104, IncomingTVDBID: 205}
	err := rpcError(conflict, "could not update metadata")
	detail := rpcerror.Detail(err)
	want := map[string]string{"season": "1", "episode": "4", "retainedId": "104", "incomingId": "205"}
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || detail.GetReason() != "episode_number_conflict" || !maps.Equal(detail.GetParams(), want) {
		t.Fatalf("episode conflict error = %v, detail = %v; want %v", err, detail, want)
	}
}
