package downloadclients

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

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
	IsDefault   bool
	Settings    json.RawMessage
	HasPassword bool

	sealedSecrets pgtype.Text
}

// SameSessionConfig compares stored settings and sealed credentials, not mutable routing metadata.
func (c Client) SameSessionConfig(other Client) bool {
	return c.ID == other.ID && c.Kind == other.Kind && bytes.Equal(c.Settings, other.Settings) && c.sealedSecrets == other.sealedSecrets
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

// Default returns the enabled grab destination, or ErrClientNotFound if none exists.
func (s *Store) Default(ctx context.Context) (Client, error) {
	row, err := s.q.GetDefaultClient(ctx)
	if err != nil {
		return Client{}, storeError("get default download client", err)
	}
	return clientFromRow(row), nil
}

// WithDefault holds the routing configuration stable during dispatch. Do not fetch or record a grab here.
func (s *Store) WithDefault(ctx context.Context, use func(Client)) error {
	transaction, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		// This transaction holds a lock, not writes. Release it even if Add was acknowledged after cancellation.
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = transaction.Rollback(releaseCtx)
	}()
	// SHARE conflicts with the lock taken by mutate, but permits other readers.
	if _, err := transaction.Exec(ctx, `LOCK TABLE download_clients IN SHARE MODE`); err != nil {
		return err
	}
	row, err := s.q.WithTx(transaction).GetDefaultClient(ctx)
	if err != nil {
		return storeError("get default download client", err)
	}
	use(clientFromRow(row))
	return nil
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
	err := s.mutate(ctx, func(queries *sqlc.Queries) error {
		id, err := queries.CreateClient(ctx, sqlc.CreateClientParams{
			Name: client.Name, Kind: string(client.Kind), Enabled: client.Enabled, Settings: string(client.Settings),
		})
		if err != nil {
			return err
		}
		if len(credentials) > 0 {
			if err := queries.SetClientSecrets(ctx, sqlc.SetClientSecretsParams{ID: id, Secrets: s.seal(id, credentials)}); err != nil {
				return err
			}
		}
		if err := queries.EnsureDefaultClient(ctx); err != nil {
			return err
		}
		row, err = queries.GetClient(ctx, id)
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
	err := s.mutate(ctx, func(queries *sqlc.Queries) error {
		previous, err := queries.GetClient(ctx, client.ID)
		if err != nil {
			return err
		}
		if Kind(previous.Kind) != client.Kind {
			return ErrKindChanged
		}
		if err := queries.UpdateClient(ctx, args); err != nil {
			return err
		}
		if err := queries.EnsureDefaultClient(ctx); err != nil {
			return err
		}
		row, err = queries.GetClient(ctx, client.ID)
		return err
	})
	if err != nil {
		return Client{}, storeError("update download client", err)
	}
	return clientFromRow(row), nil
}

// Delete removes a client, reporting ErrClientNotFound if it does not exist.
func (s *Store) Delete(ctx context.Context, id int32) error {
	err := s.mutate(ctx, func(queries *sqlc.Queries) error {
		count, err := queries.DeleteClient(ctx, id)
		if err != nil {
			return err
		}
		if count == 0 {
			return pgx.ErrNoRows
		}
		return queries.EnsureDefaultClient(ctx)
	})
	if err != nil {
		return storeError("delete download client", err)
	}
	return nil
}

// SetDefault switches the grab destination to an enabled client.
func (s *Store) SetDefault(ctx context.Context, id int32) error {
	err := s.mutate(ctx, func(queries *sqlc.Queries) error {
		client, err := queries.GetClient(ctx, id)
		if err != nil {
			return err
		}
		if !client.Enabled {
			return ErrClientDisabled
		}
		if client.IsDefault {
			return nil
		}
		if err := queries.ClearDefaultClient(ctx); err != nil {
			return err
		}
		return queries.SetDefaultClient(ctx, id)
	})
	if err != nil {
		return storeError("set default download client", err)
	}
	return nil
}

// Serialize configuration writes before looking at any rows, including the first create in an
// empty table. Readers still see the previous committed destination until the mutation commits.
func (s *Store) mutate(ctx context.Context, change func(*sqlc.Queries) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		queries := s.q.WithTx(tx)
		if err := queries.LockClients(ctx); err != nil {
			return err
		}
		return change(queries)
	})
}

func clientFromRow(row sqlc.DownloadClient) Client {
	return Client{
		ID: row.ID, Name: row.Name, Kind: Kind(row.Kind), Enabled: row.Enabled, IsDefault: row.IsDefault,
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
