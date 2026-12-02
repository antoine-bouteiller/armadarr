package downloadclients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

// Client holds public settings only; HasPassword is populated by the store.
type Client struct {
	ID          uuid.UUID
	Name        string
	Kind        Kind
	Enabled     bool
	Settings    json.RawMessage
	HasPassword bool
}

var (
	// ErrClientNotFound reports an unknown client ID.
	ErrClientNotFound = errors.New("download client not found")
	// ErrNameTaken reports a duplicate client name.
	ErrNameTaken = errors.New("download client name is already in use")
	// ErrKindChanged reports an attempt to change an existing client's driver kind.
	ErrKindChanged = errors.New("download client kind cannot change")
	// ErrUndecryptable tells the operator how to recover from credentials that cannot be opened.
	ErrUndecryptable error = undecryptableError{}
)

type undecryptableError struct{}

func (undecryptableError) Error() string {
	return "stored credentials cannot be decrypted, enter them again"
}
func (undecryptableError) Unwrap() error { return secrets.ErrUndecryptable }

// Store persists download client configurations in PostgreSQL.
type Store struct {
	pool   *pgxpool.Pool
	q      *sqlc.Queries
	cipher *secrets.Cipher
}

// NewStore uses cipher for credentials sealed to their corresponding client rows.
func NewStore(pool *pgxpool.Pool, cipher *secrets.Cipher) *Store {
	return &Store{pool: pool, q: sqlc.New(pool), cipher: cipher}
}

// List returns clients sorted by name without opening any credentials.
func (s *Store) List(ctx context.Context) ([]Client, error) {
	rows, err := s.q.ListClients(ctx)
	if err != nil {
		return nil, fmt.Errorf("list download clients: %w", err)
	}
	clients := make([]Client, 0, len(rows))
	for _, row := range rows {
		clients = append(clients, publicClient(row.ID, row.Name, row.Kind, row.Enabled, row.Settings, row.HasPassword))
	}
	return clients, nil
}

// Get returns a client without opening its credentials.
func (s *Store) Get(ctx context.Context, id uuid.UUID) (Client, error) {
	row, err := s.q.GetClient(ctx, id)
	if err != nil {
		return Client{}, storeError("get download client", err)
	}
	return publicClient(row.ID, row.Name, row.Kind, row.Enabled, row.Settings, row.HasPassword), nil
}

// OpenSecrets returns a client's plaintext credentials for opening its session, or nil if unset.
func (s *Store) OpenSecrets(ctx context.Context, id uuid.UUID) (json.RawMessage, error) {
	sealed, err := s.q.GetClientSecrets(ctx, id)
	if err != nil {
		return nil, storeError("get download client credentials", err)
	}
	if !sealed.Valid {
		return nil, nil
	}
	credentials, err := s.cipher.Open(sealed.String, secretsAAD(id))
	if err != nil {
		return nil, ErrUndecryptable
	}
	return credentials, nil
}

// Create assigns a UUIDv7 to client. Empty credentials mean no credentials are stored.
func (s *Store) Create(ctx context.Context, client Client, credentials json.RawMessage) (Client, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Client{}, fmt.Errorf("generate download client ID: %w", err)
	}
	row, err := s.q.CreateClient(ctx, sqlc.CreateClientParams{
		ID: id, Name: client.Name, Kind: string(client.Kind), Enabled: client.Enabled,
		Settings: string(client.Settings), Secrets: s.seal(id, credentials),
	})
	if err != nil {
		return Client{}, storeError("create download client", err)
	}
	return publicClient(row.ID, row.Name, row.Kind, row.Enabled, row.Settings, row.HasPassword), nil
}

// Update changes a client's settings without changing its driver kind. Nil credentials retain
// the stored value; a pointer to an empty message clears it; a nonempty message replaces it.
func (s *Store) Update(ctx context.Context, client Client, credentials *json.RawMessage) (Client, error) {
	args := sqlc.UpdateClientParams{
		ID: client.ID, Name: client.Name, Enabled: client.Enabled, Settings: string(client.Settings),
		ReplaceSecrets: credentials != nil,
	}
	if credentials != nil {
		args.NewSecrets = s.seal(client.ID, *credentials)
	}
	var row sqlc.UpdateClientRow
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		kind, err := q.LockClientKind(ctx, client.ID)
		if err != nil {
			return err
		}
		if Kind(kind) != client.Kind {
			return ErrKindChanged
		}
		row, err = q.UpdateClient(ctx, args)
		return err
	})
	if err != nil {
		return Client{}, storeError("update download client", err)
	}
	return publicClient(row.ID, row.Name, row.Kind, row.Enabled, row.Settings, row.HasPassword), nil
}

// Delete removes a client, reporting ErrNotFound if it does not exist.
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	count, err := s.q.DeleteClient(ctx, id)
	if err != nil {
		return storeError("delete download client", err)
	}
	if count == 0 {
		return ErrClientNotFound
	}
	return nil
}

func publicClient(id uuid.UUID, name, kind string, enabled bool, settings string, hasPassword bool) Client {
	return Client{
		ID: id, Name: name, Kind: Kind(kind), Enabled: enabled,
		Settings: json.RawMessage(settings), HasPassword: hasPassword,
	}
}

func (s *Store) seal(id uuid.UUID, credentials json.RawMessage) pgtype.Text {
	if len(credentials) == 0 {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s.cipher.Seal(credentials, secretsAAD(id)), Valid: true}
}

func secretsAAD(id uuid.UUID) string { return "download_clients.secrets:" + id.String() }

func storeError(op string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrClientNotFound
	}
	if errors.Is(err, ErrKindChanged) {
		return ErrKindChanged
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrNameTaken
	}
	return fmt.Errorf("%s: %w", op, err)
}
