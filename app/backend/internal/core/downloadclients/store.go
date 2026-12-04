package downloadclients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

// Client holds public settings and, for a stored client, its sealed credentials.
type Client struct {
	ID          int32
	Name        string
	Kind        Kind
	Enabled     bool
	Settings    json.RawMessage
	HasPassword bool

	sealedSecrets pgtype.Text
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
		clients = append(clients, clientFromRow(row))
	}
	return clients, nil
}

// Get returns a client without opening its credentials.
func (s *Store) Get(ctx context.Context, id int32) (Client, error) {
	row, err := s.q.GetClient(ctx, id)
	if err != nil {
		return Client{}, storeError("get download client", err)
	}
	return clientFromRow(row), nil
}

// OpenSecrets opens credentials from a stored client snapshot, or returns nil if unset.
func (s *Store) OpenSecrets(client Client) (json.RawMessage, error) {
	if !client.sealedSecrets.Valid {
		return nil, nil
	}
	credentials, err := s.cipher.Open(client.sealedSecrets.String, secretsAAD(client.ID))
	if err != nil {
		return nil, ErrUndecryptable
	}
	return credentials, nil
}

// Create inserts a client and seals credentials to the assigned ID. Empty credentials mean no credentials are stored.
func (s *Store) Create(ctx context.Context, client Client, credentials json.RawMessage) (Client, error) {
	var row sqlc.DownloadClient
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.q.WithTx(tx)
		var err error
		row, err = queries.CreateClient(ctx, sqlc.CreateClientParams{
			Name: client.Name, Kind: string(client.Kind), Enabled: client.Enabled, Settings: string(client.Settings),
		})
		if err != nil || len(credentials) == 0 {
			return err
		}
		row, err = queries.SetClientSecrets(ctx, sqlc.SetClientSecretsParams{ID: row.ID, Secrets: s.seal(row.ID, credentials)})
		return err
	})
	if err != nil {
		return Client{}, storeError("create download client", err)
	}
	return clientFromRow(row), nil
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
	var row sqlc.DownloadClient
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.q.WithTx(tx)
		kind, err := queries.LockClientKind(ctx, client.ID)
		if err != nil {
			return err
		}
		if Kind(kind) != client.Kind {
			return ErrKindChanged
		}
		row, err = queries.UpdateClient(ctx, args)
		return err
	})
	if err != nil {
		return Client{}, storeError("update download client", err)
	}
	return clientFromRow(row), nil
}

// Delete removes a client, reporting ErrNotFound if it does not exist.
func (s *Store) Delete(ctx context.Context, id int32) error {
	count, err := s.q.DeleteClient(ctx, id)
	if err != nil {
		return storeError("delete download client", err)
	}
	if count == 0 {
		return ErrClientNotFound
	}
	return nil
}

func clientFromRow(row sqlc.DownloadClient) Client {
	return Client{
		ID: row.ID, Name: row.Name, Kind: Kind(row.Kind), Enabled: row.Enabled,
		Settings: json.RawMessage(row.Settings), HasPassword: row.Secrets.Valid,
		sealedSecrets: row.Secrets,
	}
}

func (s *Store) seal(id int32, credentials json.RawMessage) pgtype.Text {
	if len(credentials) == 0 {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s.cipher.Seal(credentials, secretsAAD(id)), Valid: true}
}

func secretsAAD(id int32) string { return "download_clients.secrets:" + strconv.Itoa(int(id)) }

func storeError(operation string, err error) error {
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
	return fmt.Errorf("%s: %w", operation, err)
}
