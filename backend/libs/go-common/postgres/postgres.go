// Package postgres opens a service's pgx connection pool from a credential file
// (config.SecretFile, rendered by Vault Agent — docs/backend-plan.html §9.6) and provides its
// readiness check.
//
// Vault issues a short-lived Postgres user and rewrites the file before it expires, so the
// pool re-reads the file every time it opens a connection, and recycles connections well
// before the credential's lifetime ends.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
)

const (
	// Vault's credential TTL is 1h (infra/README.md, B0.6). A connection authenticated with
	// a user that Vault has revoked keeps its session but loses its privileges, so every
	// connection is replaced at half that lifetime (plus up to 20% jitter).
	defaultMaxConnLifetime = 30 * time.Minute
	startupPingTimeout     = 5 * time.Second
)

// Options tunes the pool; zero values select the defaults.
type Options struct {
	MaxConns        int32         // 0 = pgx default: max(4, number of CPUs)
	MaxConnLifetime time.Duration // 0 = 30m; must stay below the credential TTL
	// RuntimeParams are session settings sent at connect, e.g. plan_cache_mode; nil keeps the server's.
	RuntimeParams map[string]string
}

// Open builds the pool and pings once, so a bad URL or unreachable database stops the
// service at startup instead of at its first request.
func Open(ctx context.Context, url config.SecretFile, opts Options) (*pgxpool.Pool, error) {
	s, err := url.Read()
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	cfg, err := pgxpool.ParseConfig(s.Reveal())
	if err != nil {
		return nil, invalidURL(url)
	}
	cfg.MaxConnLifetime = defaultMaxConnLifetime
	if opts.MaxConnLifetime > 0 {
		cfg.MaxConnLifetime = opts.MaxConnLifetime
	}
	cfg.MaxConnLifetimeJitter = cfg.MaxConnLifetime / 5
	if opts.MaxConns > 0 {
		cfg.MaxConns = opts.MaxConns
	}
	for k, v := range opts.RuntimeParams {
		cfg.ConnConfig.RuntimeParams[k] = v
	}
	cfg.BeforeConnect = func(_ context.Context, cc *pgx.ConnConfig) error {
		return useCurrentCredential(url, cc)
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: create pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, startupPingTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: initial ping: %w", err) // pgconn's connect errors name user/host, never the password
	}
	return pool, nil
}

// Check is the readiness check for the pool.
func Check(pool *pgxpool.Pool) health.Check {
	return health.Check{Name: "postgres", Fn: pool.Ping}
}

// useCurrentCredential re-reads the file so a new connection logs in with whatever user
// Vault issued last.
func useCurrentCredential(url config.SecretFile, cc *pgx.ConnConfig) error {
	s, err := url.Read()
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	current, err := pgx.ParseConfig(s.Reveal())
	if err != nil {
		return invalidURL(url)
	}
	cc.User = current.User
	cc.Password = current.Password
	return nil
}

// invalidURL never includes the parser's message: pgconn redacts passwords from parse
// errors only on a best-effort basis (its own source says a static message is the only
// guarantee), and this string ends up in logs.
func invalidURL(url config.SecretFile) error {
	return fmt.Errorf("postgres: %s does not hold a valid connection URL", url.Path())
}

// Unreachable is true when Postgres cannot take the query at all (refused or dropped connection,
// shutting down, out of connections) as opposed to rejecting it: the caller answers UNAVAILABLE.
func Unreachable(err error) bool {
	var netErr net.Error // includes pgconn.ConnectError
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "57P01", "57P02", "57P03", "53300": // admin shutdown, crash shutdown, cannot connect now, too many connections
			return true
		}
		return strings.HasPrefix(pgErr.Code, "08") // connection exceptions
	}
	return errors.As(err, &netErr)
}
