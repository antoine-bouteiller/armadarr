package grabbing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/qbittorrent"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

type capturedAddition struct {
	category, magnet, file string
	status                 int
}

func submissionClient(t *testing.T, clients *downloadclients.Store, name string, calls chan<- capturedAddition, statuses <-chan int) downloadclients.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/v2/sync/maindata":
			_, _ = io.WriteString(writer, `{"rid":1,"full_update":true,"torrents":{}}`)
		case "/api/v2/torrents/add":
			request.Body = http.MaxBytesReader(writer, request.Body, 4096)
			if request.Method != http.MethodPost || request.ParseMultipartForm(4096) != nil { //nolint:gosec // the loopback test limits the full body above
				t.Error("unexpected torrent add request")
				writer.WriteHeader(http.StatusBadRequest)
				return
			}
			defer func() { _ = request.MultipartForm.RemoveAll() }()
			call := capturedAddition{category: request.FormValue("category"), magnet: request.FormValue("urls"), status: http.StatusOK}
			if file, _, err := request.FormFile("torrents"); err == nil {
				content, err := io.ReadAll(file)
				_ = file.Close()
				if err != nil {
					t.Errorf("read multipart torrent: %v", err)
				}
				call.file = string(content)
			}
			select {
			case call.status = <-statuses:
			default:
			}
			select {
			case calls <- call:
			default:
				t.Error("too many add calls")
			}
			writer.WriteHeader(call.status)
			if call.status == http.StatusOK {
				_, _ = io.WriteString(writer, "Ok.")
			}
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	settings, err := json.Marshal(qbittorrent.Settings{URL: server.URL, MovieCategory: "films", SeriesCategory: "tv"})
	if err != nil {
		t.Fatal(err)
	}
	client, err := clients.Create(t.Context(), downloadclients.Client{Name: name, Kind: downloadclients.KindQbittorrent, Settings: settings, Enabled: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func runSubmissionQueue(t *testing.T, queue *downloadclients.Queue, count int) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("queue shutdown: %v", err)
		}
	})
	_, events := queue.Subscribe(ctx)
	go func() { done <- queue.Run(ctx) }()
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	for {
		views := queue.Snapshot()
		if len(views) == count && !slices.ContainsFunc(views, func(view downloadclients.ClientQueue) bool { return view.State.Status != downloadclients.Connected }) {
			return
		}
		select {
		case _, ok := <-events:
			if !ok {
				t.Fatal("queue closed before connecting")
			}
		case <-timeout.C:
			t.Fatalf("queue did not connect: %v", views)
		}
	}
}

func assertDestinationCall(t *testing.T, calls <-chan capturedAddition, want capturedAddition) {
	t.Helper()
	select {
	case got := <-calls:
		if got != want {
			t.Fatalf("destination call = %+v, want %+v", got, want)
		}
	default:
		t.Fatal("missing add at the destination")
	}
}

func TestSubmissionRoutesToCurrentDefaultWithoutFallback(t *testing.T) {
	pool := submissionCatalog(t)
	ctx := t.Context()
	clients := downloadclients.NewStore(pool, nil)
	callsA, callsB := make(chan capturedAddition, 8), make(chan capturedAddition, 8)
	statuses := make(chan int, 1)
	first := submissionClient(t, clients, "A", callsA, nil)
	assertDefault := func(id int32) {
		t.Helper()
		current, err := clients.Default(ctx)
		if err != nil || current.ID != id {
			t.Fatalf("default = %d, %v; want %d", current.ID, err, id)
		}
	}
	assertDefault(first.ID)
	second := submissionClient(t, clients, "B", callsB, statuses)
	assertDefault(first.ID)
	if err := clients.SetDefault(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	assertDefault(second.ID)

	source := &listingFixture{file: []byte(pairTorrent)}
	tracker := activity.NewStore(pool)
	queue := downloadclients.NewQueue(clients, []downloadclients.Driver{qbittorrent.Driver{}}, nil)
	domain := New(pool, source, clients, queue, tracker)
	queue.SetActivity(tracker, domain.IdentifyPoll)
	runSubmissionQueue(t, queue, 2)

	movie := submissionHashRelease(arrivalTitle, "c")
	if id, _, err := domain.SubmitManual(ctx, Target{MovieID: 1}, movie, nil, nil); err != nil || id != movie.InfoHash {
		t.Fatalf("movie magnet = %q, %v", id, err)
	}
	assertDestinationCall(t, callsB, capturedAddition{category: "films", magnet: movie.Magnet, status: http.StatusOK})

	const torrentID = "ab3de1b480c7102e3c26b357a9b8e1d8fa6f5e4b"
	pack := indexers.Release{IndexerID: 1, Title: episodePairTitle}
	if id, _, err := domain.SubmitManual(ctx, Target{EpisodeID: 2}, pack, nil, nil); err != nil || id != torrentID {
		t.Fatalf("hashless torrent = %q, %v", id, err)
	}
	assertDestinationCall(t, callsB, capturedAddition{category: "tv", file: pairTorrent, status: http.StatusOK})
	assertEpisodeHistory(t, pool, torrentID, 2, 3)

	other := submissionHashRelease("Alien.1979.1080p.BluRay.x264-GRP", "e")
	statuses <- http.StatusUnsupportedMediaType
	if err := domain.Evaluate(ctx, []indexers.Release{other}); !errors.Is(err, ErrSubmission) {
		t.Fatalf("definite refusal = %v", err)
	}
	assertDestinationCall(t, callsB, capturedAddition{category: "films", magnet: other.Magnet, status: http.StatusUnsupportedMediaType})
	var history, links, blocked int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM history WHERE download_id=$1),
		(SELECT count(*) FROM activity_links WHERE item_id=$1),
		(SELECT count(*) FROM release_blocklist WHERE info_hash=$1)`, other.InfoHash).Scan(&history, &links, &blocked); err != nil || history != 0 || links != 0 || blocked != 0 {
		t.Fatalf("refused identity recorded history=%d, links=%d, blocklist=%d: %v", history, links, blocked, err)
	}
	if err := domain.Evaluate(ctx, []indexers.Release{other}); err != nil {
		t.Fatalf("subsequent batch = %v", err)
	}
	assertDestinationCall(t, callsB, capturedAddition{category: "films", magnet: other.Magnet, status: http.StatusOK})
	if len(callsA) != 0 || len(callsB) != 0 || source.fetches != 4 {
		t.Fatalf("unexpected retries/failover: A=%d, B=%d, fetches=%d", len(callsA), len(callsB), source.fetches)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM history WHERE event='grabbed' AND data::jsonb->>'client_id'=$1::integer::text`, second.ID).Scan(&history); err != nil || history != 4 {
		t.Fatalf("history for default B = %d, %v", history, err)
	}
}

func TestSubmissionRequiresRunningConfiguration(t *testing.T) {
	for _, mismatch := range []string{"categories", "credentials", "unpolled generation"} {
		t.Run(mismatch, func(t *testing.T) {
			domain, source, queue := submissionDomain(t, submissionCatalog(t))
			ctx := t.Context()
			switch mismatch {
			case "categories":
				submissionSQL(t, domain.pool, `UPDATE download_clients SET settings='{"movie_category":"changed"}'`)
			case "credentials":
				cipher, err := secrets.New(make([]byte, 32))
				if err != nil {
					t.Fatal(err)
				}
				clients := downloadclients.NewStore(domain.pool, cipher)
				password := json.RawMessage(`{"password":"first"}`)
				queue.client, err = clients.Update(ctx, queue.client, &password)
				if err != nil {
					t.Fatal(err)
				}
				password = json.RawMessage(`{"password":"second"}`)
				if _, err := clients.Update(ctx, queue.client, &password); err != nil {
					t.Fatal(err)
				}
			case "unpolled generation":
				queue.session = uuid.New()
			}
			id, _, err := domain.SubmitManual(ctx, Target{MovieID: 1}, submissionHashRelease(arrivalTitle, "c"), nil, nil)
			if !errors.Is(err, ErrUnavailable) || id != "" || source.fetches != 0 || len(queue.adds) != 0 {
				t.Fatalf("mismatched session: id=%q, err=%v, fetches=%d, adds=%d", id, err, source.fetches, len(queue.adds))
			}
		})
	}
}

func TestSubmissionDoesNotFollowReplacementSession(t *testing.T) {
	pool := submissionCatalog(t)
	clients := downloadclients.NewStore(pool, nil)
	calls := make(chan capturedAddition, 1)
	client := submissionClient(t, clients, "A", calls, nil)
	queue := downloadclients.NewQueue(clients, []downloadclients.Driver{qbittorrent.Driver{}}, nil)
	source := &listingFixture{onFetch: func() { queue.Start(client) }}
	tracker := activity.NewStore(pool)
	domain := New(pool, source, clients, queue, tracker)
	queue.SetActivity(tracker, domain.IdentifyPoll)
	runSubmissionQueue(t, queue, 1)
	id, _, err := domain.SubmitManual(t.Context(), Target{MovieID: 1}, submissionHashRelease(arrivalTitle, "c"), nil, nil)
	if !errors.Is(err, ErrUnavailable) || id != "" || len(calls) != 0 {
		t.Fatalf("replacement session: id=%q err=%v adds=%d", id, err, len(calls))
	}
}

type fetchPollSession struct {
	automaticSession
	poll func(context.Context) ([]downloadclients.Item, error)
}

func (s *fetchPollSession) Open(_, _ json.RawMessage) (downloadclients.Session, error) {
	return s, nil
}

func (s *fetchPollSession) Poll(ctx context.Context) ([]downloadclients.Item, error) {
	return s.poll(ctx)
}

func (s *fetchPollSession) Delete(context.Context, []string, bool) error { return nil }

func TestSubmissionOrdersPollAndDeleteAroundFetch(t *testing.T) {
	for _, present := range []bool{false, true} {
		name := "pre-Add snapshot preserves reservation"
		if present {
			name = "new listing identity prevents Add"
		}
		t.Run(name, func(t *testing.T) {
			pool := submissionCatalog(t)
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			clients := downloadclients.NewStore(pool, nil)
			client := submissionClient(t, clients, "A", nil, nil)
			release := submissionHashRelease(arrivalTitle, "c")
			release.Magnet = submissionHashRelease(arrivalTitle, "d").Magnet
			duringFetch, observed, resume := make(chan struct{}), make(chan struct{}), make(chan struct{})
			session := new(fetchPollSession)
			session.poll = func(ctx context.Context) ([]downloadclients.Item, error) {
				items, err := session.automaticSession.Poll(ctx)
				select {
				case <-duringFetch:
					items = append(items, downloadclients.Item{ID: "marker"})
					if present {
						items = append(items, downloadclients.Item{ID: release.InfoHash})
					}
					select {
					case <-observed:
					default:
						close(observed)
					}
					select {
					case <-resume:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				default:
				}
				return items, err
			}
			tracker := activity.NewStore(pool)
			queue := downloadclients.NewQueue(clients, []downloadclients.Driver{session}, nil)
			source := &listingFixture{onFetch: func() {
				if err := queue.Delete(ctx, client.ID, queue.Snapshot()[0].State.SessionID, []string{"other"}, false); err != nil {
					t.Errorf("delete during Fetch: %v", err)
					return
				}
				close(duringFetch)
				select {
				case <-observed:
				case <-ctx.Done():
				}
			}}
			domain := New(pool, source, clients, queue, tracker)
			queue.SetActivity(tracker, domain.IdentifyPoll)
			runSubmissionQueue(t, queue, 1)
			_, events := queue.Subscribe(ctx)
			done := make(chan struct{})
			var id string
			var err error
			go func() {
				defer close(done)
				id, _, err = domain.SubmitManual(ctx, Target{MovieID: 1}, release, nil, nil)
			}()
			select {
			case <-observed:
			case <-ctx.Done():
				t.Fatal("no poll during Fetch")
			}
			select {
			case <-done:
			case <-time.After(100 * time.Millisecond):
			}
			close(resume)
			<-done
			for !tracker.Present(client.ID, "marker") {
				select {
				case <-events:
				case <-ctx.Done():
					t.Fatal("pre-Add snapshot never reconciled")
				}
			}
			links, readErr := tracker.Reservations(ctx)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if present {
				if !errors.Is(err, ErrSubmission) || id != "" || len(links) != 0 || session.added != 0 {
					t.Fatalf("newly present listing: id=%q, err=%v, links=%v, adds=%d", id, err, links, session.added)
				}
			} else if err != nil || len(links) != 1 || links[0].ItemID != id || links[0].MovieID != 1 || links[0].Pending {
				t.Fatalf("accepted reservation: id=%q err=%v links=%v", id, err, links)
			}
		})
	}
}

type heldAddition struct {
	*downloadclients.Queue
	clientID        int32
	started, resume chan struct{}
}

func (q heldAddition) AddIdentifiedToSession(ctx context.Context, id int32, session uuid.UUID, addition downloadclients.Addition) (string, error) {
	if id == q.clientID {
		close(q.started)
		select {
		case <-q.resume:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return q.Queue.AddIdentifiedToSession(ctx, id, session, addition)
}

func TestOverlappingSubmissionsAcrossDefaultSwitch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	pool := submissionCatalog(t)
	clients := downloadclients.NewStore(pool, nil)
	first := submissionClient(t, clients, "A", nil, nil)
	second := submissionClient(t, clients, "B", nil, nil)
	queue := downloadclients.NewQueue(clients, []downloadclients.Driver{new(automaticSession)}, nil)
	tracker := activity.NewStore(pool)
	held := heldAddition{queue, first.ID, make(chan struct{}), make(chan struct{})}
	domain := New(pool, new(listingFixture), clients, held, tracker)
	queue.SetActivity(tracker, domain.IdentifyPoll)
	runSubmissionQueue(t, queue, 2)
	submit := func(digit string) <-chan error {
		result := make(chan error, 1)
		go func() {
			_, err := domain.submitAutomatic(ctx, Offer{Release: submissionHashRelease(arrivalTitle, digit), Media: activity.Media{MovieID: 1}})
			result <- err
		}()
		return result
	}
	firstResult := submit("a")
	select {
	case <-held.started:
	case <-ctx.Done():
		t.Fatal("first add did not start")
	}
	whileAdding, stopSwitch := context.WithTimeout(ctx, 150*time.Millisecond)
	switchErr := clients.SetDefault(whileAdding, second.ID)
	stopSwitch()
	close(held.resume)
	if err := <-firstResult; err != nil {
		t.Fatal(err)
	}
	if !errors.Is(switchErr, context.DeadlineExceeded) {
		t.Fatalf("switch while Add is in flight = %v; want blocked", switchErr)
	}
	if err := clients.SetDefault(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-submit("b"); err != nil {
		t.Fatal(err)
	}
	links, err := tracker.Reservations(ctx)
	if err != nil || len(links) != 1 || links[0].ClientID != first.ID || links[0].MovieID != 1 {
		t.Fatalf("overlapping grabs: %v, %v", links, err)
	}
}

func TestSubmissionDoesNotUseDefaultChangedDuringFetch(t *testing.T) {
	pool := submissionCatalog(t)
	ctx := t.Context()
	clients := downloadclients.NewStore(pool, nil)
	calls := make(chan capturedAddition, 1)
	first := submissionClient(t, clients, "A", calls, nil)
	second := submissionClient(t, clients, "B", calls, nil)
	source := &listingFixture{onFetch: func() {
		if err := clients.SetDefault(ctx, second.ID); err != nil {
			t.Fatal(err)
		}
	}}
	tracker := activity.NewStore(pool)
	queue := downloadclients.NewQueue(clients, []downloadclients.Driver{qbittorrent.Driver{}}, nil)
	domain := New(pool, source, clients, queue, tracker)
	queue.SetActivity(tracker, domain.IdentifyPoll)
	runSubmissionQueue(t, queue, 2)
	movie := submissionHashRelease(arrivalTitle, "c")
	if id, _, err := domain.SubmitManual(ctx, Target{MovieID: 1}, movie, nil, nil); id != "" || !errors.Is(err, ErrUnavailable) || source.fetches != 1 || len(calls) != 0 {
		t.Fatalf("default switched from %d to %d during fetch: id=%q, err=%v, fetches=%d, calls=%d", first.ID, second.ID, id, err, source.fetches, len(calls))
	}
}

type uncertainDestination struct {
	clients map[int32]downloadclients.Client
	adds    []int32
}

func (q *uncertainDestination) Session(id int32) (downloadclients.Client, uuid.UUID, bool) {
	client, ok := q.clients[id]
	return client, fixtureSession, ok
}

func (q *uncertainDestination) AddIdentifiedToSession(_ context.Context, id int32, _ uuid.UUID, _ downloadclients.Addition) (string, error) {
	q.adds = append(q.adds, id)
	if len(q.adds) == 1 {
		return "", downloadclients.ErrUnconfirmedAdd
	}
	return "", nil
}

func TestUnresolvedGrabFencesIdentityAndCoverageAcrossDefaultSwitch(t *testing.T) {
	pool := submissionCatalog(t)
	ctx := t.Context()
	clients := downloadclients.NewStore(pool, nil)
	first := submissionClient(t, clients, "A", nil, nil)
	second := submissionClient(t, clients, "B", nil, nil)
	tracker := activity.NewStore(pool)
	poll := func(id int32) {
		t.Helper()
		if err := tracker.WithClient(ctx, id, func(locked *activity.Locked) error {
			return locked.Reconcile(ctx, fixtureSession, "films", "tv", nil, nil)
		}); err != nil {
			t.Fatal(err)
		}
	}
	poll(first.ID)
	queue := &uncertainDestination{clients: map[int32]downloadclients.Client{first.ID: first, second.ID: second}}
	source := new(listingFixture)
	domain := New(pool, source, clients, queue, tracker)
	release := submissionHashRelease(arrivalTitle, "a")
	if _, _, err := domain.SubmitManual(ctx, Target{MovieID: 1}, release, nil, nil); !errors.Is(err, ErrSubmission) {
		t.Fatalf("unconfirmed add: %v", err)
	}
	if err := clients.SetDefault(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	poll(second.ID)
	overlap := submissionHashRelease(arrivalTitle, "b")
	sameHash := submissionHashRelease("Alien.1979.1080p.BluRay.x264-GRP", "a")
	if err := domain.Evaluate(ctx, []indexers.Release{overlap}); err != nil || len(queue.adds) != 1 || source.fetches != 1 {
		t.Fatalf("RSS did not skip fenced coverage: %v, adds=%v, fetches=%d", err, queue.adds, source.fetches)
	}
	if id, _, err := domain.SubmitManual(ctx, Target{MovieID: 2}, sameHash, nil, nil); id != "" || !errors.Is(err, ErrSubmission) || len(queue.adds) != 1 {
		t.Fatalf("manual resubmitted fenced hash: id=%q, err=%v, adds=%v", id, err, queue.adds)
	}
	poll(first.ID)
	if id, _, err := domain.SubmitManual(ctx, Target{MovieID: 1}, overlap, nil, nil); id != overlap.InfoHash || err != nil || !slices.Equal(queue.adds, []int32{first.ID, second.ID}) {
		t.Fatalf("A's poll did not clear fence: id=%q, err=%v, adds=%v", id, err, queue.adds)
	}
}
