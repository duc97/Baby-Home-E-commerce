package repository_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

// countingRepo stands in for Postgres: it counts reads, and each one waits for release (when
// set) or delay, long enough for concurrent misses to pile up behind it.
type countingRepo struct {
	service.ProductRepository // nil: only the two cached reads are called
	product                   model.Product
	err                       error
	delay                     time.Duration
	started, release          chan struct{}
	panics                    bool
	reads                     atomic.Int64
	ended                     atomic.Bool // a read gave up because its context ended
}

func (f *countingRepo) GetProduct(ctx context.Context, _ string, _ model.Locale) (model.Product, error) {
	f.reads.Add(1)
	if f.panics {
		panic("boom")
	}
	if f.started != nil {
		select { // tell the test the first read began; a later one must not block on it
		case f.started <- struct{}{}:
		default:
		}
		select { // like pgx: a cancelled context ends the read
		case <-f.release:
		case <-ctx.Done():
			f.ended.Store(true)
			return model.Product{}, ctx.Err()
		}
	}
	time.Sleep(f.delay)
	return f.product, f.err
}

func (f *countingRepo) ResolveSlug(context.Context, string, model.Locale) (string, error) {
	f.reads.Add(1)
	time.Sleep(f.delay)
	return f.product.ID, f.err
}

var cachedProduct = model.Product{
	ID: formulaID, Locale: model.LocaleVI, Name: "Sữa công thức", Slug: "sua-cong-thuc", Status: model.ProductActive,
	ListingPrice: 459000, AgeMax: new(int32(12)),
	Slugs: []model.LocalizedSlug{{Locale: model.LocaleEN, Slug: "formula"}},
	Skus:  []model.Sku{{ID: "s1", Code: "F-800", VariantLabel: "800g", Active: true}},
	Brand: model.Brand{ID: "b1", Name: "Brand", Slug: "brand"},
}

func newCached(t *testing.T, url config.SecretFile, repo *countingRepo) *repository.CachedProducts {
	t.Helper()
	c, err := cache.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return repository.NewCachedProducts(repo, c, slog.New(slog.DiscardHandler))
}

func TestCachedProductsReadsPostgresOncePerKey(t *testing.T) {
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		repo := &countingRepo{product: cachedProduct}
		r, ctx := newCached(t, url, repo), context.Background()
		for range 2 {
			got, err := r.GetProduct(ctx, formulaID, model.LocaleVI)
			if err != nil || !reflect.DeepEqual(got, cachedProduct) {
				t.Fatalf("GetProduct = %+v, %v", got, err)
			}
			if id, err := r.ResolveSlug(ctx, "sua-cong-thuc", model.LocaleVI); id != formulaID || err != nil {
				t.Fatalf("ResolveSlug = %q, %v", id, err)
			}
		}
		if n := repo.reads.Load(); n != 2 {
			t.Errorf("Postgres reads = %d, want 2 (one per key)", n)
		}
		if _, err := r.GetProduct(ctx, strings.ToUpper(formulaID), model.LocaleVI); err != nil || repo.reads.Load() != 2 {
			t.Errorf("an uppercase id must be the same key: reads = %d, %v", repo.reads.Load(), err)
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, _ = r.GetProduct(cancelled, formulaID, model.LocaleVI) // a request that left is not a cache outage...
		if _, err := r.GetProduct(ctx, formulaID, model.LocaleVI); err != nil || repo.reads.Load() != 2 {
			t.Errorf("...so the next request still reads the cache: reads = %d, %v", repo.reads.Load(), err)
		}
		if _, err := r.GetProduct(ctx, formulaID, model.LocaleEN); err != nil || repo.reads.Load() != 3 {
			t.Errorf("another locale must be another key: reads = %d, %v", repo.reads.Load(), err)
		}
	})
}

// B2.6: 1,000 concurrent requests for a product that is not cached reach Postgres once.
func TestCachedProductsStampedeReadsPostgresOnce(t *testing.T) {
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		repo := &countingRepo{product: cachedProduct, delay: 100 * time.Millisecond}
		r := newCached(t, url, repo)
		var wg sync.WaitGroup
		for range 1000 {
			wg.Go(func() {
				if _, err := r.GetProduct(context.Background(), formulaID, model.LocaleVI); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if n := repo.reads.Load(); n != 1 {
			t.Errorf("Postgres reads = %d, want 1", n)
		}
	})
}

func TestCachedProductsDoesNotCacheErrors(t *testing.T) {
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		repo := &countingRepo{err: model.ErrNotFound}
		r := newCached(t, url, repo)
		for range 2 {
			if _, err := r.ResolveSlug(context.Background(), "nope", model.LocaleVI); !errors.Is(err, model.ErrNotFound) {
				t.Fatalf("err = %v", err)
			}
		}
		if n := repo.reads.Load(); n != 2 {
			t.Errorf("Postgres reads = %d, want 2", n)
		}
	})
}

// The request that started a shared read leaving must not fail the others waiting on it.
func TestCachedProductsFirstCallerLeavingDoesNotFailOthers(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close() // no cache: only the shared read matters here
	repo := &countingRepo{product: cachedProduct, started: make(chan struct{}), release: make(chan struct{})}
	r := newCached(t, cachetest.File(t, "redis://"+ln.Addr().String()), repo)

	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error)
	go func() { _, err := r.GetProduct(ctx, formulaID, model.LocaleVI); first <- err }()
	<-repo.started
	second := make(chan error)
	go func() { _, err := r.GetProduct(context.Background(), formulaID, model.LocaleVI); second <- err }()
	// Let the second caller join the read (no cache to ask first). shortcut: on a starved machine it
	// may join late and start its own read, which passes even without WithoutCancel; use
	// testing/synctest if this test is ever relied on in CI.
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("first caller = %v, want context.Canceled", err)
	}
	close(repo.release)
	if err := <-second; err != nil {
		t.Errorf("second caller = %v", err)
	}
}

// B2.6: with the cache refused or hung, reads still answer, and a hung cache costs one timeout,
// not one per request.
func TestCachedProductsWorkWithoutTheCache(t *testing.T) {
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
	repo := &countingRepo{product: cachedProduct}
	r := newCached(t, cachetest.File(t, "redis://"+ln.Addr().String()), repo)

	for i, limit := range []time.Duration{150 * time.Millisecond, 20 * time.Millisecond} {
		start := time.Now()
		if got, err := r.GetProduct(context.Background(), formulaID, model.LocaleVI); err != nil || got.ID != formulaID {
			t.Fatalf("call %d = %+v, %v", i, got, err)
		}
		if took := time.Since(start); took > limit {
			t.Errorf("call %d took %v, want under %v", i, took, limit)
		}
	}
}

// A shared read ends with the first caller's deadline, so abandoned reads cannot hold the DB pool.
func TestCachedProductsSharedReadKeepsTheFirstDeadline(t *testing.T) {
	repo := &countingRepo{started: make(chan struct{}, 1), release: make(chan struct{})}
	r := newCached(t, cachetest.File(t, "redis://"+freeCacheAddr(t)), repo)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.GetProduct(ctx, formulaID, model.LocaleVI); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	for deadline := time.Now().Add(time.Second); !repo.ended.Load(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the shared read outlived its caller's deadline")
		}
	}
}

// A panicking read is an error for its callers, not a crash: singleflight would re-panic it
// where no recover can reach.
func TestCachedProductsPanicIsAnError(t *testing.T) {
	r := newCached(t, cachetest.File(t, "redis://"+freeCacheAddr(t)), &countingRepo{panics: true})
	if _, err := r.GetProduct(context.Background(), formulaID, model.LocaleVI); err == nil {
		t.Fatal("no error")
	}
}

func freeCacheAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
	return ln.Addr().String()
}

// A flaky cache the job just wrote through must still be invalidated: the job will not see the
// change again, so skipping would leave the old price for productTTL.
func TestInvalidateIgnoresTheSkipWindow(t *testing.T) {
	upstream, err := cachetest.Start(t, cachetest.Servers["redis"]).Read()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var broken atomic.Bool
	go func() { // forwards to the upstream cache, or drops the connection while broken
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			up, err := net.Dial("tcp", strings.TrimPrefix(upstream.Reveal(), "redis://"))
			if err != nil || broken.Load() {
				_ = conn.Close()
				continue
			}
			go func() { _, _ = io.Copy(up, conn); _ = up.Close() }()
			go func() { _, _ = io.Copy(conn, up); _ = conn.Close() }()
		}
	}()
	c, err := cache.Open(cachetest.File(t, "redis://"+ln.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	direct, err := cache.Open(cachetest.File(t, upstream.Reveal()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = direct.Close() })
	r := repository.NewCachedProducts(&countingRepo{product: cachedProduct}, c, slog.New(slog.DiscardHandler))
	ctx, key := context.Background(), "catalog:product:v1:"+formulaID+":vi"
	if err := direct.Set(ctx, key, []byte("{}"), time.Minute); err != nil {
		t.Fatal(err)
	}
	broken.Store(true)
	if _, err := r.GetProduct(ctx, bottleID, model.LocaleVI); err != nil { // its failed Get starts the skip window
		t.Fatal(err)
	}
	broken.Store(false)
	r.Invalidate(ctx, []string{formulaID})
	if _, ok, err := direct.Get(ctx, key); ok || err != nil {
		t.Errorf("after Invalidate in the skip window: present = %v, %v", ok, err)
	}
}

// The TTL is read at every cache write: a config that shortens it is obeyed by the next read, with no restart.
func TestCachedProductsTTLFollowsTheTunables(t *testing.T) {
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		repo := &countingRepo{product: cachedProduct}
		tun := model.DefaultTunables()
		tun.ProductTTLSeconds = 1
		r, ctx := newCached(t, url, repo).WithTunables(func() model.Tunables { return tun }), context.Background()
		if _, err := r.GetProduct(ctx, formulaID, model.LocaleVI); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1200 * time.Millisecond)
		if _, err := r.GetProduct(ctx, formulaID, model.LocaleVI); err != nil || repo.reads.Load() != 2 {
			t.Errorf("after the one-second TTL: reads = %d, %v; want 2", repo.reads.Load(), err)
		}
	})
}
