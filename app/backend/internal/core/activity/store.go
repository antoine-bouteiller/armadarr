// Package activity owns library attribution, grab history and release blocklists.
package activity

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// Media is a movie or an exact episode set belonging to one series.
type Media struct {
	MovieID, SeriesID int32
	EpisodeIDs        []int32
}

// Link identifies one client's attribution; a pending removal is not proof of presence.
type Link struct {
	Media
	ClientID          int32
	ItemID, Origin    string
	AlternateID       string
	Pending, Imported bool
	LinkedAt          time.Time // generation, unchanged by a proven alias rekey
	// EpisodeIDs is the prediction; this is the inspected coverage, or the prediction before inspection.
	EffectiveEpisodeIDs []int32
}

// Grab carries accepted release metadata only, never a fetch URL or magnet.
type Grab struct {
	Media
	ClientID, IndexerID                                                     int32
	ItemID, InfoHash, SourceTitle, ClientName, IndexerName, Quality, Origin string
	AlternateID                                                             string
	ListingTitle                                                            string // transient; persist only its fingerprint
	SizeBytes                                                               int64
	Score                                                                   *int64 // the custom format score, nil when unknown
}

// Item is the identity and classification input from a successful complete poll.
type Item struct{ ID, Name, Category, AlternateID string }

// Identification has either complete Media, Ambiguous, or neither (unidentified).
type Identification struct {
	Media
	Ambiguous bool
}

// Identify receives both candidate kinds when a category is shared.
type Identify func(context.Context, Item, bool, bool) (Identification, error)

// Store coordinates one service's queue polls, submissions and removals. Share a single instance.
type Store struct {
	pool         *pgxpool.Pool
	queries      *sqlc.Queries
	mu           sync.Mutex
	gates        map[int32]chan struct{}
	clients      map[int32]*clientState
	attempts     map[int32]attempt
	issues       *tasks.Reporter
	importIssues *tasks.Reporter
}
type clientState struct {
	session   uuid.UUID
	uncertain bool
	present   map[string]Item
	aliases   map[string]string // alternate hash -> live queue key; never a second queue item
	ambiguous map[string]bool
	// Acknowledged by the client, but not yet committed to history/blocklist.
	unrecordedDeletes map[string]string // item id -> history origin
}

// Locked is bound to one client for the duration of a WithClient callback.
type Locked struct {
	s     *Store
	id    int32
	state *clientState
}

// NewStore starts with no fresh observations, regardless of persistent history.
func NewStore(pool *pgxpool.Pool) *Store {
	issues := tasks.NewStore(pool)
	return &Store{
		pool: pool, queries: sqlc.New(pool), gates: make(map[int32]chan struct{}), clients: make(map[int32]*clientState), attempts: make(map[int32]attempt),
		issues: issues.Reporter("downloads.activity"), importIssues: issues.Reporter(ImportIssueSource),
	}
}

// WithClient orders operations on the same client, including their remote I/O.
func (s *Store) WithClient(ctx context.Context, clientID int32, action func(*Locked) error) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.mu.Lock()
		gate := s.gates[clientID]
		if gate == nil {
			gate = make(chan struct{})
			s.gates[clientID] = gate
			state := s.clients[clientID]
			if state == nil {
				state = &clientState{present: make(map[string]Item)}
			}
			s.mu.Unlock()
			defer func() {
				s.mu.Lock()
				delete(s.gates, clientID)
				close(gate)
				s.mu.Unlock()
			}()
			return action(&Locked{s, clientID, state})
		}
		s.mu.Unlock()
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Ready requires a successful observation of this session.
func (locked *Locked) Ready(session uuid.UUID) bool {
	return session != uuid.Nil && locked.state.session == session && !locked.state.uncertain
}

// Uncertain fences the client until a later successful complete poll.
func (locked *Locked) Uncertain() { locked.state.uncertain = true }

// Present includes queue keys and known aliases, even outside managed categories.
func (s *Store) Present(clientID int32, itemID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if state := s.clients[clientID]; state != nil {
		return state.hasID(itemID)
	}
	return false
}

// Present checks the selected client while its gate is held.
func (locked *Locked) Present(itemID string) bool {
	return locked.state.hasID(itemID)
}

var (
	// ErrInvalidMedia indicates a missing title, invalid shape, or episodes outside the target series.
	ErrInvalidMedia = errors.New("invalid library coverage")
	// ErrConflict indicates a stale decision or an item that already has an attribution.
	ErrConflict = errors.New("download attribution changed")
	errData     = errors.New("activity storage unavailable")
	errIdentity = errors.New("invalid download identity")
	errMatch    = errors.New("download identification unavailable")
)

// Database errors may quote offending inputs. Only expose closed domain errors and cancellation.
func safe(err error) error {
	if err == nil {
		return nil
	}
	for _, allowed := range []error{context.Canceled, context.DeadlineExceeded, ErrInvalidMedia, ErrConflict, errIdentity, errMatch} {
		if errors.Is(err, allowed) {
			return allowed
		}
	}
	return errData
}

func private(value string) bool {
	lower := strings.ToLower(value)
	return strings.Contains(lower, "://") || strings.Contains(lower, "magnet:") || strings.Contains(lower, "passkey=") || strings.Contains(lower, "apikey=") || strings.ContainsAny(value, "\x00\r\n")
}

func display(value string) string {
	if private(value) {
		return "[redacted]"
	}
	return value
}
func validID(id string) bool { return id != "" && !private(id) }
func (m Media) normalized() (Media, error) {
	m.EpisodeIDs = slices.Clone(m.EpisodeIDs)
	slices.Sort(m.EpisodeIDs)
	m.EpisodeIDs = slices.Compact(m.EpisodeIDs)
	if m.MovieID > 0 && m.SeriesID == 0 && len(m.EpisodeIDs) == 0 {
		m.EpisodeIDs = []int32{}
		return m, nil
	}
	if m.MovieID == 0 && m.SeriesID > 0 && len(m.EpisodeIDs) > 0 && m.EpisodeIDs[0] > 0 {
		return m, nil
	}
	return Media{}, ErrInvalidMedia
}

func validate(ctx context.Context, queries *sqlc.Queries, m Media) error {
	found, err := queries.ValidateMedia(ctx, sqlc.ValidateMediaParams{MovieID: m.MovieID, SeriesID: m.SeriesID, EpisodeIds: m.EpisodeIDs})
	if err == nil && !found {
		return ErrInvalidMedia
	}
	return err
}

type record struct {
	Link
	sourceTitle, hash, quality, titleFingerprint string
	indexerID                                    int32
	awaitingObservation, inObservationGrace      bool
	prediction                                   []int32 // Stored prediction, including IDs since removed from the catalog.
	// Movie reservations use a single zero; episode reservations contain only unimported IDs.
	remaining []int32
}

func records(ctx context.Context, queries *sqlc.Queries, clientID *int32, itemIDs []string) ([]record, error) {
	rows, err := queries.ListLinks(ctx, sqlc.ListLinksParams{ClientID: clientID, ItemIds: itemIDs})
	if err != nil {
		return nil, err
	}
	links := make([]record, len(rows))
	for i, row := range rows {
		links[i] = recordFromRow(row)
	}
	return links, nil
}

func recordFromRow(row sqlc.ListLinksRow) record {
	return record{
		Link: Link{
			Media:    Media{MovieID: row.MovieID, SeriesID: row.SeriesID, EpisodeIDs: row.Episodes},
			ClientID: row.ClientID, ItemID: row.ItemID, Origin: row.Origin, AlternateID: row.AlternateHash,
			Pending: row.Pending, LinkedAt: row.LinkedAt, EffectiveEpisodeIDs: row.EffectiveEpisodes,
			Imported: len(row.Remaining) == 0 && (row.MovieID != 0 || len(row.EffectiveEpisodes) != 0),
		},
		sourceTitle: row.SourceTitle, hash: row.InfoHash, quality: string(row.Quality), indexerID: row.IndexerID,
		titleFingerprint: row.TitleFingerprint, awaitingObservation: row.AwaitingObservation, inObservationGrace: row.InObservationGrace,
		prediction: row.EpisodeIds, remaining: row.Remaining,
	}
}

// Links returns attributions including imported coverage; filter by originating client.
func (s *Store) Links(ctx context.Context, clientID int32) ([]Link, error) {
	rows, err := records(ctx, s.queries, &clientID, nil)
	if err != nil {
		return nil, safe(err)
	}
	links := make([]Link, len(rows))
	for i := range rows {
		links[i] = rows[i].Link
	}
	return links, nil
}

// Reservations returns coverage still awaiting import across clients, projecting the remaining set
// into EpisodeIDs for reservation consumers. Use Links to read the original prediction.
func (s *Store) Reservations(ctx context.Context) ([]Link, error) {
	rows, err := records(ctx, s.queries, nil, nil)
	if err != nil {
		return nil, safe(err)
	}
	var reserved []Link
	for _, link := range rows {
		if len(link.remaining) == 0 {
			continue
		}
		if link.SeriesID != 0 {
			link.EpisodeIDs = link.remaining
		}
		reserved = append(reserved, link.Link)
	}
	return reserved, nil
}

func insertLink(ctx context.Context, queries *sqlc.Queries, link record) error {
	if err := validate(ctx, queries, link.Media); err != nil {
		return err
	}
	count, err := queries.InsertLink(ctx, sqlc.InsertLinkParams{
		ClientID: link.ClientID, ItemID: link.ItemID, MovieID: link.MovieID, SeriesID: link.SeriesID, EpisodeIds: link.EpisodeIDs,
		Origin: link.Origin, SourceTitle: link.sourceTitle, InfoHash: link.hash, Quality: sqlc.Quality(link.quality), IndexerID: link.indexerID,
		AlternateHash: link.AlternateID, AwaitingObservation: link.awaitingObservation, TitleFingerprint: link.titleFingerprint,
	})
	if err == nil && count == 0 {
		return ErrConflict
	}
	return err
}

func addHistory(ctx context.Context, queries *sqlc.Queries, link record, event sqlc.HistoryEvent, data []byte) error {
	return queries.AddHistory(ctx, sqlc.AddHistoryParams{
		Event: event, MovieID: link.MovieID, SeriesID: link.SeriesID, SourceTitle: link.sourceTitle,
		DownloadID: link.ItemID, Data: string(data), EpisodeIds: link.EpisodeIDs,
	})
}
