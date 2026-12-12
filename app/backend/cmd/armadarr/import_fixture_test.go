package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	rpc "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	qb "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/qbittorrent"
)

// The peer owns torrent state and removes its listed payload files on an accepted delete.
// Parsing, linking and publishing are the running server's responsibility.
type importTorrent struct {
	Hash        string           `json:"hash"`
	Name        string           `json:"name"`
	Category    string           `json:"category"`
	State       string           `json:"state"`
	SavePath    string           `json:"save_path"`
	ContentPath string           `json:"content_path"`
	MoveTo      string           `json:"-"` // When set, switch save paths during each file-list read.
	Files       []qb.TorrentFile `json:"-"`
}
type importPeer struct {
	mu             sync.Mutex
	torrents       map[string]importTorrent
	deleted        []string // "<hash> deleteFiles=<bool>"
	refuseDeletes  bool
	refusedDeletes int
	polls          atomic.Int32
	manifests      atomic.Int32
}

func (p *importPeer) serve(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	enc := json.NewEncoder(w)
	switch r.URL.Path {
	case "/api/v2/sync/maindata":
		_ = enc.Encode(map[string]any{"rid": p.polls.Add(1), "full_update": true, "torrents": p.torrents})
	case "/api/v2/torrents/info":
		records := []importTorrent{}
		if item, ok := p.torrents[r.URL.Query().Get("hashes")]; ok {
			records = append(records, item)
		}
		_ = enc.Encode(records)
	case "/api/v2/torrents/files":
		item, ok := p.torrents[r.URL.Query().Get("hash")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		p.manifests.Add(1)
		if item.MoveTo != "" {
			item.SavePath, item.MoveTo = item.MoveTo, item.SavePath
			p.torrents[item.Hash] = item
		}
		_ = enc.Encode(item.Files)
	case "/api/v2/torrents/delete":
		if p.refuseDeletes {
			p.refusedDeletes++
			http.Error(w, "delete refused", http.StatusConflict)
			return
		}
		deleteFiles := r.PostFormValue("deleteFiles")
		for hash := range strings.SplitSeq(r.PostFormValue("hashes"), "|") {
			if deleteFiles == "true" {
				item := p.torrents[hash]
				for _, file := range item.Files {
					if err := os.Remove(filepath.Join(item.SavePath, file.Name)); err != nil && !os.IsNotExist(err) {
						http.Error(w, err.Error(), http.StatusInternalServerError)
						return
					}
				}
			}
			delete(p.torrents, hash)
			p.deleted = append(p.deleted, hash+" deleteFiles="+deleteFiles)
		}
	default:
		http.NotFound(w, r)
	}
}

type importServer struct {
	db              config.Postgres
	exec            func(string, ...any)
	row             func(string, ...any) interface{ Scan(...any) error }
	root, downloads string
	guide           *guideStub
	peer            importPeer
	url             string
	app             *started
	client          *connect.Client
	clientID        int32
}

func newImportServer(t *testing.T, kind string) *importServer {
	t.Helper()
	server := &importServer{db: dbtest.New(t), peer: importPeer{torrents: make(map[string]importTorrent)}}
	pool, err := database.Open(t.Context(), server.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	server.exec = func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	server.row = func(sql string, args ...any) interface{ Scan(...any) error } {
		return pool.QueryRow(t.Context(), sql, args...)
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server.root, server.downloads = filepath.Join(base, "library"), filepath.Join(base, "downloads")
	for _, p := range []string{server.root, server.downloads} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	body, err := os.ReadFile("testdata/trash-guide.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	server.guide = newGuideStub(t, body)
	stub := httptest.NewServer(http.HandlerFunc(server.peer.serve))
	t.Cleanup(stub.Close)
	server.url = stub.URL
	server.start(t)
	syncMemoryGuide(t, server.client, server.app.done)
	// Seed an already-registered catalog. No metadata lookups or fake import rows.
	server.exec(`INSERT INTO root_folders(media_kind,path) VALUES ($1,$2)`, kind, server.root)
	return server
}

func (server *importServer) start(t *testing.T) {
	t.Helper()
	server.app = startWithEnv(t, server.db, server.guide.download, map[string]string{"ARMADARR_DOWNLOAD_ROOT": server.downloads, "ARMADARR_ENCRYPTION_KEY": testEncryptionKey, "TMDB_API_URL": "http://127.0.0.1:1", "TVDB_API_URL": "http://127.0.0.1:1"})
	waitHealthy(t, server.app.health, server.app.done)
	server.client = profileClient(server.app)
}

func (server *importServer) enable(t *testing.T) {
	t.Helper()
	server.clientID = createDownloadClient(t, downloadClients{clients: rpc.NewDownloadClientServiceClient(server.client)}, qbittorrentSettings("Local", server.url, true)).GetId()
}

func (server *importServer) show(t *testing.T) {
	t.Helper()
	dir := filepath.Join(server.root, "Signal")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	server.exec(`INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at,refreshed_at)
 SELECT 100,200,'Signal','signal','','en','en','ended','standard',$1,true,id,now(),now() FROM quality_profiles WHERE trash_id=$2`, dir, memorySeriesProfile)
	server.exec(`INSERT INTO seasons VALUES(1,1,true); INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at)
 SELECT 1,1,n,100+n,'Part '||n,'','2020-01-01' FROM generate_series(1,6) n`)
}

func (server *importServer) torrent(t *testing.T, id, name, category, state string, files ...string) {
	t.Helper()
	item := importTorrent{Hash: id, Name: name, Category: category, State: state, SavePath: server.downloads, Files: []qb.TorrentFile{}}
	item.ContentPath = server.downloads
	if len(files) == 1 {
		item.ContentPath = filepath.Join(item.SavePath, files[0])
	}
	for _, name := range files {
		info, err := os.Stat(filepath.Join(server.downloads, name))
		if err != nil {
			t.Fatal(err)
		}
		item.Files = append(item.Files, qb.TorrentFile{Name: name, Size: info.Size(), Priority: 1, Progress: 1})
	}
	server.peer.mu.Lock()
	defer server.peer.mu.Unlock()
	server.peer.torrents[id] = item
}

func (server *importServer) wait(t *testing.T, what string, ready func() bool) {
	t.Helper()
	for deadline := time.Now().Add(12 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if ready() {
			return
		}
		if time.Now().After(deadline) {
			var links string
			var credits int
			err := server.row(`SELECT coalesce(json_agg(row(item_id,episode_ids,inspected_episode_ids,pending))::text,'[]'),(SELECT count(*) FROM history WHERE event='imported') FROM activity_links`).Scan(&links, &credits)
			t.Fatalf("timed out waiting for %s; polls=%d manifests=%d; links=%s credits=%d (%v); issues=%v", what, server.peer.polls.Load(), server.peer.manifests.Load(), links, credits, err, server.issues(t))
		}
	}
}

func (server *importServer) waitDeleted(t *testing.T, id string) {
	t.Helper()
	server.wait(t, id+" deleted with files", func() bool {
		server.peer.mu.Lock()
		defer server.peer.mu.Unlock()
		return slices.Contains(server.peer.deleted, id+" deleteFiles=true")
	})
	// The acknowledgement reaches the peer before the next queue snapshot.
	server.wait(t, id+" absent from the queue", func() bool { return server.item(t, id) == nil })
}

func (server *importServer) item(t *testing.T, id string) *pb.DownloadItem {
	t.Helper()
	res, err := rpc.NewDownloadQueueServiceClient(server.client).GetQueue(t.Context(), &pb.GetQueueRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, queue := range res.GetQueues() {
		if queue.GetClientId() == server.clientID {
			for _, item := range queue.GetItems() {
				if item.GetId() == id {
					return item
				}
			}
		}
	}
	return nil
}

func (server *importServer) issues(t *testing.T) []*pb.Issue {
	t.Helper()
	res, err := rpc.NewIssueServiceClient(server.client).ListIssues(t.Context(), &pb.ListIssuesRequest{IncludeDismissed: true})
	if err != nil {
		t.Fatal(err)
	}
	var out []*pb.Issue
	for _, issue := range res.GetIssues() {
		if issue.GetSource() == "downloads.import" {
			out = append(out, issue)
		}
	}
	return out
}

func (server *importServer) issue(t *testing.T, id, file, reason string) *pb.Issue {
	t.Helper()
	for _, i := range server.issues(t) {
		if i.GetScope() == fmt.Sprintf("%d/%s", server.clientID, id) && i.GetSubject() == file && i.GetReason() == reason {
			return i
		}
	}
	return nil
}

func importFFmpeg(t *testing.T, path string, opts ...string) {
	t.Helper()
	args := []string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=32x32:rate=4:duration=2", "-f", "lavfi", "-i", "sine=sample_rate=48000:duration=2"}
	args = append(args, opts...)
	cmd := exec.CommandContext(t.Context(), "ffmpeg", append(args, path)...) //nolint:gosec // Fixed encoder and synthetic inputs in test directories.
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate media: %v: %s", err, out)
	}
}

func (server *importServer) movie(t *testing.T, name string, tmdbID int, lang string) (int32, string) {
	t.Helper()
	dir := filepath.Join(server.root, name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var id int32
	err := server.row(`INSERT INTO movies(tmdb_id,title,clean_title,year,overview,original_language,metadata_language,path,minimum_availability,digital_release_on,quality_profile_id,added_at,refreshed_at)
 SELECT $1,$2,lower($2),2020,'',$3,$3,$4,'released','2020-01-01',id,now(),now() FROM quality_profiles WHERE trash_id=$5 RETURNING id`, tmdbID, name, lang, dir, memoryMovieProfile).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id, dir
}

func (server *importServer) movieFile(t *testing.T, id int32) *pb.LibraryMediaFile {
	t.Helper()
	m, err := rpc.NewLibraryServiceClient(server.client).GetMovie(t.Context(), &pb.GetMovieRequest{Id: id})
	if err != nil {
		t.Fatal(err)
	}
	return m.GetMovie().GetFile()
}

// Compare every credit, including the client/item and exact target, and all grab events.
func (server *importServer) history(t *testing.T, want ...string) {
	t.Helper()
	var credits []string
	var grabs int
	err := server.row(`SELECT ARRAY(SELECT format('%s/%s/%s', download_id, coalesce('M'||movie_id,'S'||series_id||'E'||episode_id), data::jsonb->>'client_id') FROM history WHERE event='imported' ORDER BY 1), (SELECT count(*) FROM history WHERE event='grabbed')`).Scan(&credits, &grabs)
	if err != nil {
		t.Fatal(err)
	}
	var expected []string
	for _, w := range want {
		expected = append(expected, fmt.Sprintf("%s/%d", w, server.clientID))
	}
	slices.Sort(expected)
	if !slices.Equal(credits, expected) || grabs != 0 {
		t.Fatalf("credits=%v; grabs=%d; want credits=%v and no grabs", credits, grabs, expected)
	}
}

func readImportFile(t *testing.T, path string) string {
	t.Helper()
	contents, err := os.ReadFile(path) //nolint:gosec // Paths under generated test media roots.
	if err != nil {
		t.Fatal(err)
	}
	return string(contents)
}

func writeImportFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func importInventory(t *testing.T, dir string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			paths = append(paths, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

func (server *importServer) restartCompleted(t *testing.T) {
	t.Helper()
	server.app.stop(t)
	before := server.peer.manifests.Load()
	server.start(t)
	server.wait(t, "new session inspecting the completed torrent", func() bool { return server.peer.manifests.Load() > before })
	server.replayPolls(t)
}

func (server *importServer) replayPolls(t *testing.T) {
	t.Helper()
	start := server.peer.polls.Load()
	server.wait(t, "two more completed polls", func() bool { return server.peer.polls.Load() >= start+3 })
}
