// Package cache is the only code that talks to the Redis-protocol cache (Redis or Dragonfly,
// docs/backend-plan.html §4.4): services never import a Redis client, so switching servers is
// a change of image and URL, checked by running this package's tests against both.
//
// It holds only what a caller needs so far: Lua scripts (the gateway's rate limit, B3.6) and
// Get/Set/Del (cache-aside, B2.6, B2.10).
package cache

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

// timeout bounds every network step: a slow cache must count as a dead one, not slow the
// request down with it (§4.4).
const timeout = 100 * time.Millisecond

// go-redis logs every failed dial itself, unthrottled and outside slog: during an outage that
// is a line per request. Callers get the error and decide what to log.
func init() { redis.SetLogger(silent{}) }

type silent struct{}

func (silent) Printf(context.Context, string, ...any) {}

// Client is a pool of connections to the cache.
type Client struct{ rdb *redis.Client }

// Open builds the pool from the URL in a credential file (redis://[:password@]host:port/db).
// It does not connect: the cache is allowed to be down, and callers decide what that means.
func Open(url config.SecretFile) (*Client, error) {
	s, err := url.Read()
	if err != nil {
		return nil, fmt.Errorf("cache: %w", err)
	}
	opts, err := redis.ParseURL(s.Reveal())
	if err != nil {
		return nil, fmt.Errorf("cache: the URL in %s is not a redis:// URL", url) // never the URL: it holds the password
	}
	opts.DialTimeout, opts.ReadTimeout, opts.WriteTimeout, opts.PoolTimeout = timeout, timeout, timeout, timeout
	opts.ContextTimeoutEnabled = true // a caller's shorter deadline wins
	opts.MaxRetries = -1              // a retry spends the caller's deadline on a cache already failing it
	opts.DialerRetries = 1            // one dial, not go-redis's 5 spaced 100ms apart
	opts.DisableIdentity = true       // no CLIENT SETINFO: core commands only (§4.4 rule 2)
	return &Client{rdb: redis.NewClient(opts)}, nil
}

// Close closes the pool.
func (c *Client) Close() error { return c.rdb.Close() }

// Get returns the value at key; ok is false when there is none (a miss is not an error).
func (c *Client) Get(ctx context.Context, key string) (val []byte, ok bool, err error) {
	val, err = c.rdb.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	return val, err == nil, err
}

// GetDel returns the value at key and removes it in one step, so of two callers only one gets it
// (single-use tokens); ok is false when there is none.
func (c *Client) GetDel(ctx context.Context, key string) (val []byte, ok bool, err error) {
	val, err = c.rdb.GetDel(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	return val, err == nil, err
}

// Set stores val at key for ttl. Every key expires (docs/database-design.html §7.1): a key
// without a TTL is a slow memory leak nobody sees.
func (c *Client) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("cache: Set needs a positive TTL")
	}
	return c.rdb.Set(ctx, key, val, ttl).Err()
}

// SetIfExists stores val at key for ttl only when the key is already there (SET ... XX PX), in one step: renewing a session
// must not bring back one that was ended between the read and the write. ok is false when there was no key.
func (c *Client) SetIfExists(ctx context.Context, key string, val []byte, ttl time.Duration) (ok bool, err error) {
	if ttl <= 0 {
		return false, errors.New("cache: SetIfExists needs a positive TTL")
	}
	err = c.rdb.SetArgs(ctx, key, val, redis.SetArgs{Mode: "XX", TTL: ttl}).Err()
	if errors.Is(err, redis.Nil) { // XX and no key: nothing was set
		return false, nil
	}
	return err == nil, err
}

// Del removes the keys; absent ones are not an error. Several keys go in one command, so a
// caller must not pass thousands at once.
func (c *Client) Del(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	return c.rdb.Del(ctx, keys...).Err()
}

// Script is a Lua script. It must name every key it touches in KEYS (§4.4 rule 3):
// Dragonfly refuses a script that builds a key name itself.
type Script struct{ s *redis.Script }

// NewScript wraps src; it is sent by SHA, and in full only when the server lacks it.
func NewScript(src string) *Script { return &Script{s: redis.NewScript(src)} }

// Int runs s and returns its integer result.
func (c *Client) Int(ctx context.Context, s *Script, keys []string, args ...any) (int64, error) {
	return s.s.Run(ctx, c.rdb, keys, args...).Int64()
}
