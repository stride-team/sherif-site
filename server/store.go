package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// migrationLockID serializes migrations across instances (pg advisory lock).
const migrationLockID int64 = 0x5e1f_2026

var errInvalidDatabaseURL = errors.New("DATABASE_URL could not be parsed")

// QuoteRequest is a validated quote request.
type QuoteRequest struct {
	Service string
	Params  map[string]string
	Name    string
	Phone   string
	Comment string
}

// StoredRequest is a quote request as stored in the database.
type StoredRequest struct {
	ID        int64
	CreatedAt time.Time
	Service   string
	Params    map[string]string
	Name      string
	Phone     string
	Comment   string
	Source    string
	Status    string
}

// Store is the persistence backend used by the handlers.
type Store interface {
	CreateRequest(ctx context.Context, req QuoteRequest) (int64, error)
	ListRequests(ctx context.Context, limit int) ([]StoredRequest, error)
	Ping(ctx context.Context) error
	Close()
}

type pgStore struct {
	pool *pgxpool.Pool
}

// openPGStore connects to Postgres, pings it and applies pending migrations.
func openPGStore(ctx context.Context, databaseURL string) (*pgStore, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// Do not include the parse error: it may echo parts of the URL.
		return nil, errInvalidDatabaseURL
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	if err := migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return &pgStore{pool: pool}, nil
}

// migrate applies the embedded migrations in name order, each in its own
// transaction, recording them in schema_migrations.
func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
	version    text PRIMARY KEY,
	applied_at timestamptz DEFAULT now()
)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		body, err := migrationFiles.ReadFile(name)
		if err != nil {
			return err
		}
		version := strings.TrimSuffix(path.Base(name), ".sql")
		if err := applyMigration(ctx, pool, version, string(body)); err != nil {
			return fmt.Errorf("migration %s: %w", version, err)
		}
	}
	return nil
}

func applyMigration(ctx context.Context, pool *pgxpool.Pool, version, sql string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLockID); err != nil {
		return err
	}
	var applied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, version).Scan(&applied); err != nil {
		return err
	}
	if applied {
		return nil
	}
	// Without arguments pgx uses the simple protocol, so a file may contain
	// several statements.
	if _, err := tx.Exec(ctx, sql); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *pgStore) CreateRequest(ctx context.Context, req QuoteRequest) (int64, error) {
	params := req.Params
	if params == nil {
		params = map[string]string{}
	}
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.pool.QueryRow(ctx,
		`INSERT INTO requests (service, params, name, phone, comment)
		 VALUES ($1, $2::jsonb, $3, $4, $5)
		 RETURNING id`,
		req.Service, string(paramsJSON), req.Name, req.Phone, req.Comment,
	).Scan(&id)
	return id, err
}

func (s *pgStore) ListRequests(ctx context.Context, limit int) ([]StoredRequest, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, created_at, service, params::text, name, phone, comment, source, status
		 FROM requests
		 ORDER BY created_at DESC, id DESC
		 LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (StoredRequest, error) {
		var r StoredRequest
		var params string
		if err := row.Scan(&r.ID, &r.CreatedAt, &r.Service, &params, &r.Name, &r.Phone, &r.Comment, &r.Source, &r.Status); err != nil {
			return r, err
		}
		r.Params = decodeParams(params)
		return r, nil
	})
}

func (s *pgStore) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *pgStore) Close() { s.pool.Close() }

// decodeParams converts a stored jsonb object into string pairs. Non-string
// values (e.g. edited by hand in the database) are rendered as JSON.
func decodeParams(raw string) map[string]string {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return map[string]string{}
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
			continue
		}
		b, _ := json.Marshal(v)
		out[k] = string(b)
	}
	return out
}
