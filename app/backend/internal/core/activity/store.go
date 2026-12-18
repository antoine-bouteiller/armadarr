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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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
		pool: pool, gates: make(map[int32]chan struct{}), clients: make(map[int32]*clientState), attempts: make(map[int32]attempt),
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

func validate(ctx context.Context, transaction pgx.Tx, m Media) error {
	var found bool
	err := transaction.QueryRow(ctx, `
SELECT CASE WHEN $1::integer <> 0 THEN EXISTS (SELECT FROM movies WHERE id = $1)
            ELSE (SELECT count(*) FROM episodes WHERE series_id = $2 AND id = ANY($3::integer[])) = cardinality($3)
       END`, m.MovieID, m.SeriesID, m.EpisodeIDs).Scan(&found)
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
type reader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

const readLinks = `
SELECT client_id, item_id, coalesce(movie_id, 0), coalesce(series_id, 0), coverage.episodes,
       origin, pending, source_title, info_hash, coalesce(alternate_hash, ''), quality, coalesce(indexer_id, 0),
       coalesce(title_fingerprint, ''), awaiting_observation, awaiting_observation AND linked_at > now() - interval '2 minutes',
       linked_at, effective.episodes, l.episode_ids, ARRAY(
  SELECT episode.id FROM unnest(CASE WHEN movie_id IS NOT NULL THEN ARRAY[0] ELSE effective.episodes END) episode(id)
  WHERE NOT ` + targetWasImported + ` ORDER BY episode.id
)
FROM activity_links l
CROSS JOIN LATERAL (SELECT ARRAY(
  SELECT id FROM episodes WHERE series_id = l.series_id AND id = ANY(l.episode_ids) ORDER BY id
) AS episodes) coverage
CROSS JOIN LATERAL (SELECT ARRAY(
  SELECT id FROM episodes WHERE series_id = l.series_id
    AND id = ANY(COALESCE(l.inspected_episode_ids, l.episode_ids)) ORDER BY id
) AS episodes) effective`

func records(ctx context.Context, db reader, clientID *int32, itemIDs []string) ([]record, error) {
	return readRecords(ctx, db, readLinks+`
WHERE ($1::integer IS NULL OR client_id = $1) AND ($2::text[] IS NULL OR item_id = ANY($2))
ORDER BY client_id, item_id`, clientID, itemIDs)
}

func readRecords(ctx context.Context, db reader, query string, args ...any) ([]record, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (record, error) {
		var link record
		err := row.Scan(&link.ClientID, &link.ItemID, &link.MovieID, &link.SeriesID, &link.EpisodeIDs, &link.Origin, &link.Pending, &link.sourceTitle, &link.hash, &link.AlternateID, &link.quality, &link.indexerID, &link.titleFingerprint, &link.awaitingObservation, &link.inObservationGrace, &link.LinkedAt, &link.EffectiveEpisodeIDs, &link.prediction, &link.remaining)
		link.Imported = len(link.remaining) == 0 && (link.MovieID != 0 || len(link.EffectiveEpisodeIDs) != 0)
		return link, err
	})
}

// Links returns attributions including imported coverage; filter by originating client.
func (s *Store) Links(ctx context.Context, clientID int32) ([]Link, error) {
	rows, err := records(ctx, s.pool, &clientID, nil)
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
	rows, err := records(ctx, s.pool, nil, nil)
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

func insertLink(ctx context.Context, transaction pgx.Tx, link record) error {
	if err := validate(ctx, transaction, link.Media); err != nil {
		return err
	}
	tag, err := transaction.Exec(ctx, `
INSERT INTO activity_links (client_id, item_id, movie_id, series_id, episode_ids, origin, source_title, info_hash, quality, indexer_id, alternate_hash, awaiting_observation, title_fingerprint)
VALUES ($1, $2, nullif($3,0), nullif($4,0), $5, $6, $7, $8, $9, (SELECT id FROM indexers WHERE id = $10), nullif($11,''), $12, nullif($13,''))
ON CONFLICT (client_id, item_id) DO NOTHING`, link.ClientID, link.ItemID, link.MovieID, link.SeriesID, link.EpisodeIDs,
		link.Origin, link.sourceTitle, link.hash, link.quality, link.indexerID, link.AlternateID, link.awaitingObservation, link.titleFingerprint)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return err
}

func addHistory(ctx context.Context, transaction pgx.Tx, link record, event string, data []byte) error {
	_, err := transaction.Exec(ctx, `
INSERT INTO history (occurred_at, event, movie_id, series_id, episode_id, source_title, download_id, data)
SELECT now(), $1, nullif($2,0), nullif($3,0), episode, $4, $5, $6
FROM unnest(CASE WHEN $2::integer > 0 THEN ARRAY[NULL::integer] ELSE $7::integer[] END) episode`, event, link.MovieID, link.SeriesID, link.sourceTitle, link.ItemID, string(data), link.EpisodeIDs)
	return err
}
