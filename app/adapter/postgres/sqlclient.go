package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxConns = 10
	// minConns keeps a few connections open, so the first query after a quiet
	// spell doesn't pay for a new connection and TLS handshake.
	minConns        = 2
	maxConnIdleTime = 5 * time.Minute
	// healthCheckPeriod is how often the pool checks its idle connections.
	healthCheckPeriod = time.Minute
	pingTimeout       = 5 * time.Second
)

// querier is what both *pgxpool.Pool and pgx.Tx provide, so the same Client
// methods run on the pool or inside a transaction.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Begin(ctx context.Context) (pgx.Tx, error)
}

// NewPool connects to PostgreSQL and pings it, so a bad address or password
// fails at startup rather than on the first query. The caller closes the pool.
func NewPool(ctx context.Context, connString string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(connString)
	if err != nil {
		return nil, fmt.Errorf("postgres: parse connection string: %w", err)
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = minConns
	cfg.MaxConnIdleTime = maxConnIdleTime
	cfg.HealthCheckPeriod = healthCheckPeriod

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: create pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping %s:%d: %w", cfg.ConnConfig.Host, cfg.ConnConfig.Port, err)
	}
	return pool, nil
}

// Client runs the bot's queries. Its methods are grouped one file per table,
// and return the row types in model.go. Create it with NewClient.
type Client struct {
	db querier
}

func NewClient(pool *pgxpool.Pool) *Client {
	return &Client{db: pool}
}

// WithTx runs fn in a transaction. tx is a Client whose methods all run in
// that transaction. The transaction commits if fn returns nil and rolls back
// otherwise, including when fn panics. On a Client that is already in a
// transaction, WithTx uses a savepoint.
func (c *Client) WithTx(ctx context.Context, fn func(tx *Client) error) error {
	return pgx.BeginFunc(ctx, c.db, func(tx pgx.Tx) error {
		return fn(&Client{db: tx})
	})
}
