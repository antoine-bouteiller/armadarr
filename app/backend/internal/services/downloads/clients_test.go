package downloads_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/qbittorrent"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestUpdateClientExplicitEmptyPasswordClearsIt(t *testing.T) {
	t.Parallel()
	store := testStore(t)
	client, err := store.Create(t.Context(), downloadclients.Client{
		Name: "box", Kind: downloadclients.KindQbittorrent,
		Settings: json.RawMessage(`{"url":"http://seedbox.test","username":"admin"}`),
	}, json.RawMessage(`{"password":"old-password"}`))
	if err != nil {
		t.Fatal(err)
	}
	api := armadarrv1connect.NewDownloadClientServiceClient(serveDownloads(t, store, qbittorrent.Driver{}))
	var empty string
	res, err := api.UpdateClient(t.Context(), &pb.UpdateClientRequest{Client: &pb.DownloadClient{
		Id: client.ID.String(), Name: client.Name,
		Settings: &pb.DownloadClient_Qbittorrent{Qbittorrent: &pb.QbittorrentSettings{
			Url: "http://seedbox.test", Username: "admin", Password: &empty, HasPassword: true,
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if settings := res.GetClient().GetQbittorrent(); settings == nil || settings.GetHasPassword() || settings.Password != nil {
		t.Fatal("update response contains a password or reports that one still exists")
	}
	persisted, err := store.Get(t.Context(), client.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.OpenSecrets(persisted)
	if err != nil || len(got) != 0 {
		t.Fatalf("cleared credentials: opened %d bytes, err %v", len(got), err)
	}
}

type openDriver struct {
	open func() downloadclients.Session
}

func (openDriver) Kind() downloadclients.Kind { return downloadclients.KindQbittorrent }
func (d openDriver) Open(_, _ json.RawMessage) (downloadclients.Session, error) {
	return d.open(), nil
}

func TestDeleteClientCannotCommitDuringSessionReplacement(t *testing.T) {
	t.Parallel()
	store := testStore(t)
	client, err := store.Create(t.Context(), downloadclients.Client{
		Name: "box", Kind: downloadclients.KindQbittorrent,
		Settings: json.RawMessage(`{"url":"http://seedbox.test"}`),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	replacing, replaced := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(replaced) })
	defer release()
	opens := 0
	driver := openDriver{open: func() downloadclients.Session {
		opens++
		if opens == 2 {
			// The first Open validated the update; this one opens the committed session.
			close(replacing)
			<-replaced
		}
		return actionSession{}
	}}
	api := armadarrv1connect.NewDownloadClientServiceClient(serveDownloads(t, store, driver))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	updated := make(chan error, 1)
	go func() {
		_, err := api.UpdateClient(ctx, &pb.UpdateClientRequest{Client: &pb.DownloadClient{
			Id: client.ID.String(), Name: client.Name, Enabled: true,
			Settings: &pb.DownloadClient_Qbittorrent{Qbittorrent: &pb.QbittorrentSettings{Url: "http://seedbox.test"}},
		}})
		updated <- err
	}()
	select {
	case <-replacing:
	case err := <-updated:
		t.Fatalf("update ended before opening the replacement session: %v", err)
	case <-ctx.Done():
		t.Fatal("update did not reach session replacement")
	}

	deleteCtx, cancelDelete := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancelDelete()
	_, err = api.DeleteClient(deleteCtx, &pb.DeleteClientRequest{ClientId: client.ID.String()})
	if connect.CodeOf(err) != connect.CodeDeadlineExceeded {
		t.Fatalf("delete while a session is being replaced: got %v, want DeadlineExceeded", err)
	}
	persisted, err := store.Get(ctx, client.ID)
	if err != nil || !persisted.Enabled {
		t.Fatalf("expected the committed update to remain until session replacement finishes, got enabled=%t, err=%v", persisted.Enabled, err)
	}
	release()
	if err := <-updated; err != nil {
		t.Fatalf("update did not finish: %v", err)
	}
}
