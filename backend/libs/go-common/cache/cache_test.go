package cache_test

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

var incr = cache.NewScript(`return redis.call('INCR', KEYS[1])`)

func open(t *testing.T, url config.SecretFile) *cache.Client {
	t.Helper()
	c, err := cache.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestScriptRunsOnEveryServer(t *testing.T) {
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		c := open(t, url)
		for want := int64(1); want <= 2; want++ { // the first run loads the script, the second runs it by SHA
			if got, err := c.Int(context.Background(), incr, []string{"test:n"}); err != nil || got != want {
				t.Fatalf("run %d = %d, %v", want, got, err)
			}
		}
	})
}

// §4.4 rule 3: a script that builds its own key name runs on Redis and is refused by Dragonfly.
// If this ever passes on Dragonfly, someone enabled allow-undeclared-keys (--default_lua_flags
// etc.) and rule 3 is no longer enforced by the server.
func TestUndeclaredKeyScript(t *testing.T) {
	built := cache.NewScript(`redis.call('SET', 'test:built:' .. ARGV[1], 1, 'PX', 1000) return 1`)
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		c := open(t, url)
		for run := 1; run <= 2; run++ { // first run: EVALSHA, NOSCRIPT, EVAL; second: EVALSHA
			_, err := c.Int(context.Background(), built, nil, "a")
			if strings.HasPrefix(t.Name(), "TestUndeclaredKeyScript/dragonfly") {
				if err == nil || !strings.Contains(err.Error(), "undeclared key") {
					t.Fatalf("run %d on Dragonfly = %v; want an undeclared key error", run, err)
				}
			} else if err != nil {
				t.Fatalf("run %d on Redis: %v", run, err)
			}
		}
	})
}

func TestGetSetOnEveryServer(t *testing.T) {
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		c, ctx := open(t, url), context.Background()
		if _, ok, err := c.Get(ctx, "test:k"); ok || err != nil {
			t.Fatalf("miss = %v, %v; want false, nil", ok, err)
		}
		if err := c.Set(ctx, "test:k", []byte("v"), 0); err == nil {
			t.Fatal("Set without a TTL succeeded")
		}
		if err := c.Set(ctx, "test:k", []byte("v"), 50*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if v, ok, err := c.Get(ctx, "test:k"); string(v) != "v" || !ok || err != nil {
			t.Fatalf("hit = %q, %v, %v", v, ok, err)
		}
		time.Sleep(100 * time.Millisecond)
		if _, ok, err := c.Get(ctx, "test:k"); ok || err != nil {
			t.Fatalf("after the TTL = %v, %v; want a miss", ok, err)
		}
	})
}

func TestGetDelGivesTheValueOnce(t *testing.T) {
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		c, ctx := open(t, url), context.Background()
		if err := c.Set(ctx, "test:once", []byte("v"), time.Minute); err != nil {
			t.Fatal(err)
		}
		if v, ok, err := c.GetDel(ctx, "test:once"); string(v) != "v" || !ok || err != nil {
			t.Fatalf("first GetDel = %q, %v, %v", v, ok, err)
		}
		if _, ok, err := c.GetDel(ctx, "test:once"); ok || err != nil {
			t.Fatalf("second GetDel = %v, %v; want a miss", ok, err)
		}
	})
}

func TestSetIfExistsRenewsOnlyAKeyThatIsThere(t *testing.T) {
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		c, ctx := open(t, url), context.Background()
		if ok, err := c.SetIfExists(ctx, "test:renew", []byte("v"), time.Minute); ok || err != nil {
			t.Fatalf("SetIfExists of a missing key = %v, %v; want false, nil", ok, err)
		}
		if _, ok, err := c.Get(ctx, "test:renew"); ok || err != nil {
			t.Fatalf("a missing key was created: %v, %v", ok, err)
		}
		if err := c.Set(ctx, "test:renew", []byte("old"), 50*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if ok, err := c.SetIfExists(ctx, "test:renew", []byte("new"), time.Minute); !ok || err != nil {
			t.Fatalf("SetIfExists of a key that is there = %v, %v; want true, nil", ok, err)
		}
		time.Sleep(100 * time.Millisecond) // past the old TTL: the renewal gave it a new one
		if v, ok, err := c.Get(ctx, "test:renew"); string(v) != "new" || !ok || err != nil {
			t.Fatalf("after the old TTL = %q, %v, %v; want the new value", v, ok, err)
		}
		if _, err := c.SetIfExists(ctx, "test:renew", []byte("v"), 0); err == nil {
			t.Fatal("SetIfExists without a TTL succeeded")
		}
	})
}

func TestDelOnEveryServer(t *testing.T) {
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		c, ctx := open(t, url), context.Background()
		for _, k := range []string{"test:a", "test:b", "test:keep"} {
			if err := c.Set(ctx, k, []byte("v"), time.Minute); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.Del(ctx, "test:a", "test:b", "test:absent"); err != nil {
			t.Fatal(err)
		}
		for k, want := range map[string]bool{"test:a": false, "test:b": false, "test:keep": true} {
			if _, ok, err := c.Get(ctx, k); ok != want || err != nil {
				t.Errorf("%s present = %v, %v; want %v", k, ok, err, want)
			}
		}
		if err := c.Del(ctx); err != nil {
			t.Errorf("Del with no keys: %v", err)
		}
	})
}

// A cache that accepts connections but never answers must fail the call within the timeout,
// not hold the request for go-redis's default seconds.
func TestAHungCacheFailsFast(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }() // held open, never answered
		}
	}()
	c := open(t, cachetest.File(t, "redis://"+ln.Addr().String()))

	start := time.Now()
	if _, err := c.Int(context.Background(), incr, []string{"test:n"}); err == nil {
		t.Fatal("a cache that never answers returned no error")
	}
	if took := time.Since(start); took > 250*time.Millisecond { // one read timeout, no retry
		t.Errorf("took %v", took)
	}
}

// Nothing listening: the call fails at once, not after go-redis's dial retries (400ms).
func TestARefusedCacheFailsAtOnce(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := open(t, cachetest.File(t, "redis://"+ln.Addr().String()))
	_ = ln.Close()

	start := time.Now()
	if _, err := c.Int(context.Background(), incr, []string{"test:n"}); err == nil {
		t.Fatal("no error")
	}
	if took := time.Since(start); took > 50*time.Millisecond {
		t.Errorf("took %v", took)
	}
}

func TestABadURLIsNotPrinted(t *testing.T) {
	_, err := cache.Open(cachetest.File(t, "http://user:s3cret@cache:6379"))
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("err = %v", err)
	}
}
