package downloads_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/downloads"
)

func TestDownloadActivityChoicesUpdateQueueAndReleasePendingCoverage(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := downloadclients.NewStore(pool, nil)
	client, err := store.Create(ctx, downloadclients.Client{
		Name: "series client", Kind: downloadclients.KindQbittorrent, Enabled: true,
		Settings: json.RawMessage(`{"movie_category":"","series_category":"tv"}`),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var seriesID int32
	var episodes []int32
	if err := pool.QueryRow(ctx, `
		WITH profile AS (
			INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
			VALUES ('series','Activity test',true,'[]','DVD',0,0,0,'activity-test') RETURNING id
		), show AS (
			INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
			SELECT 9,19,'Show','show','','en','en','continuing','standard','/series/show',true,id,now() FROM profile RETURNING id
		), season AS (
			INSERT INTO seasons(series_id,season_number,selected) SELECT id,1,true FROM show RETURNING series_id,season_number
		), episode AS (
			INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview)
			SELECT series_id,season_number,n,n,'Episode '||n,'' FROM season CROSS JOIN generate_series(2,4) n RETURNING id,episode_number
		)
		SELECT (SELECT id FROM show), array_agg(id ORDER BY episode_number) FROM episode`).Scan(&seriesID, &episodes); err != nil {
		t.Fatal(err)
	}
	const missingID = "gone-torrent"
	const itemID = "Unattributed-Torrent"
	previous := activity.NewStore(pool)
	if err := previous.WithClient(ctx, client.ID, func(locked *activity.Locked) error {
		if err := locked.Accepted(ctx, activity.Grab{
			Media: activity.Media{SeriesID: seriesID, EpisodeIDs: episodes[:1]}, ClientID: client.ID,
			ItemID: missingID, InfoHash: missingID, SourceTitle: "Gone", Quality: "DVD", Origin: "automatic",
		}); err != nil {
			return err
		}
		return locked.Reconcile(ctx, uuid.New(), "", "tv", []activity.Item{{ID: missingID}}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	// A new process finds that a previously observed torrent is missing.
	activityStore := activity.NewStore(pool)
	item := downloadclients.Item{ID: itemID, Name: "An incomplete release", Category: "tv", Status: downloadclients.Completed}
	drivers := []downloadclients.Driver{staticDriver{itemSession{item: item}}}
	queue := downloadclients.NewQueue(store, drivers, nil)
	queue.SetActivity(activityStore, func() activity.Identify {
		return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
			return activity.Identification{Ambiguous: true}, nil
		}
	})
	queueCtx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- queue.Run(queueCtx) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	server := connect.NewServer()
	service := downloads.New(store, queue, drivers)
	service.Register(server)
	service.RegisterActivity(server)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	rpc := connect.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL))
	queueRPC := armadarrv1connect.NewDownloadQueueServiceClient(rpc)
	api := armadarrv1connect.NewDownloadActivityServiceClient(rpc)
	watch, err := queueRPC.WatchQueue(ctx, &pb.WatchQueueRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = watch.Close() }()
	for connected := false; !connected; {
		msg, err := watch.Receive()
		if err != nil {
			t.Fatal(err)
		}
		connected = msg.GetClientStateChanged().GetState().GetStatus() == pb.ConnectionStatus_CONNECTION_STATUS_CONNECTED
		for _, q := range msg.GetSnapshot().GetQueues() {
			connected = connected || q.GetState().GetStatus() == pb.ConnectionStatus_CONNECTION_STATUS_CONNECTED
		}
	}
	issues, err := tasks.NewStore(pool).ListIssues(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	found := make(map[string]tasks.StoredIssue)
	for _, issue := range issues {
		if issue.Source == "downloads.activity" && issue.Scope == strconv.Itoa(int(client.ID)) {
			found[issue.Subject] = issue
		}
	}
	if len(found) != 2 || found[itemID].Reason != "ambiguous_download" || found[missingID].Reason != "pending_removal_with_episodes" {
		t.Fatalf("initial issues: %+v", issues)
	}
	assertReserved := func(id string, want []int32, pending bool) {
		t.Helper()
		links, err := activityStore.Reservations(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if id == "" && len(links) == 0 {
			return
		}
		if len(links) != 1 || links[0].ItemID != id || links[0].Pending != pending ||
			links[0].SeriesID != seriesID || !slices.Equal(links[0].EpisodeIDs, want) {
			t.Fatalf("reservations = %+v, want %q covering %v (pending=%t)", links, id, want, pending)
		}
	}
	assertReserved(missingID, episodes[:1], true)
	removal := &pb.ResolveRemovalRequest{ClientId: client.ID, ItemId: missingID, IssueId: found[missingID].ID}
	if _, err := api.ResolveRemoval(ctx, removal); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing removal choice = %v; want InvalidArgument", err)
	}
	withoutBlocklist := false
	removal.Blocklist = &withoutBlocklist
	removal.IssueId = 0
	if _, err := api.ResolveRemoval(ctx, removal); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing removal issue ID = %v; want InvalidArgument", err)
	}
	removal.IssueId = found[itemID].ID
	if _, err := api.ResolveRemoval(ctx, removal); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("another active issue's ID = %v; want FailedPrecondition", err)
	}
	removal.IssueId = found[missingID].ID
	if _, err := api.ResolveRemoval(ctx, removal); err != nil {
		t.Fatal(err)
	}
	if _, err := api.ResolveRemoval(ctx, removal); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("repeated removal choice = %v; want FailedPrecondition", err)
	}
	assertReserved("", nil, false)
	var blocks int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM release_blocklist`).Scan(&blocks); err != nil || blocks != 0 {
		t.Fatalf("release without blocklist: count %d; error %v", blocks, err)
	}

	confirm := &pb.ConfirmCoverageRequest{ClientId: client.ID, ItemId: itemID, Coverage: &pb.DownloadCoverage{
		Media: &pb.DownloadCoverage_Series{Series: &pb.DownloadEpisodeCoverage{SeriesId: seriesID, EpisodeIds: episodes[1:]}},
	}}
	if _, err := api.ConfirmCoverage(ctx, confirm); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing coverage issue ID = %v; want InvalidArgument", err)
	}
	confirm.IssueId = found[itemID].ID
	if _, err := api.ConfirmCoverage(ctx, confirm); err != nil {
		t.Fatal(err)
	}
	for {
		msg, err := watch.Receive()
		if err != nil {
			t.Fatal(err)
		}
		changed := msg.GetItemsChanged()
		if changed.GetClientId() != client.ID || len(changed.GetUpserted()) != 1 {
			continue
		}
		got := changed.GetUpserted()[0]
		link := got.GetLink()
		if got.GetId() != itemID || link.GetImported() || got.GetStatus() != pb.DownloadStatus_DOWNLOAD_STATUS_COMPLETED ||
			link.GetOrigin() != pb.DownloadLinkOrigin_DOWNLOAD_LINK_ORIGIN_OPERATOR ||
			link.GetCoverage().GetSeries().GetSeriesId() != seriesID || !slices.Equal(link.GetCoverage().GetSeries().GetEpisodeIds(), episodes[1:]) {
			t.Fatalf("confirmation did not publish exact link alone: %+v", got)
		}
		break
	}
	assertReserved(itemID, episodes[1:], false)
	var grabs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM history WHERE event='grabbed' AND download_id=$1`, itemID).Scan(&grabs); err != nil || grabs != 0 {
		t.Fatalf("operator link should not be recorded as a grab: count %d; error %v", grabs, err)
	}
	issues, err = tasks.NewStore(pool).ListIssues(ctx, true)
	if err != nil || len(issues) != 0 {
		t.Fatalf("resolved issues were not cleared: %+v; error %v", issues, err)
	}

	// The raw torrent is already complete; the exact import events change only its link.
	if _, err := pool.Exec(ctx, `INSERT INTO history(occurred_at,event,series_id,episode_id,source_title,download_id,data)
		SELECT now(),'imported',$1,unnest($2::integer[]),'Imported',$3,jsonb_build_object('client_id',$4::integer)::text`,
		seriesID, episodes[1:], itemID, client.ID); err != nil {
		t.Fatal(err)
	}
	for {
		msg, err := watch.Receive()
		if err != nil {
			t.Fatal(err)
		}
		changes := msg.GetItemsChanged().GetUpserted()
		if len(changes) == 0 {
			continue
		}
		item := changes[0]
		if !item.GetLink().GetImported() || item.GetStatus() != pb.DownloadStatus_DOWNLOAD_STATUS_COMPLETED ||
			!slices.Equal(item.GetLink().GetCoverage().GetSeries().GetEpisodeIds(), episodes[1:]) {
			t.Fatalf("import progress lost the original queue status or exact episode link: %+v", item)
		}
		break
	}
	assertReserved("", nil, false)
}
