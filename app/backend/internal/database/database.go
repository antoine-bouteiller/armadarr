// Package database opens the PostgreSQL pool and applies the schema migrations.
package database

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
)

// Open connects to PostgreSQL over the Unix socket in cfg and verifies the connection.
func Open(ctx context.Context, cfg config.Postgres) (*pgxpool.Pool, error) {
	if !strings.HasPrefix(cfg.SocketDir, "/") || strings.Contains(cfg.SocketDir, ",") {
		return nil, errors.New("postgres: the host must be one absolute socket directory")
	}
	poolCfg, err := pgxpool.ParseConfig(connString(cfg))
	if err != nil {
		return nil, fmt.Errorf("postgres config: %w", err)
	}
	poolCfg.ConnConfig.Password = cfg.Password

	socket := filepath.Join(cfg.SocketDir, ".s.PGSQL."+strconv.Itoa(int(cfg.Port)))
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("postgres at %s: %w", socket, err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres at %s: %w", socket, err)
	}
	return pool, nil
}

// connString names every setting explicitly, so PG* environment variables cannot change them, and
// omits the password.
func connString(cfg config.Postgres) string {
	query := url.Values{
		"host":    {cfg.SocketDir},
		"port":    {strconv.Itoa(int(cfg.Port))},
		"dbname":  {cfg.Database},
		"user":    {cfg.Username},
		"sslmode": {"disable"},
	}
	return "postgres://?" + query.Encode()
}
