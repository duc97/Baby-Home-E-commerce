package repository_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

// Advisory lock keys of repository/listing.go (unexported there).
const (
	lockListingPrices = 2026102001
	lockProductStats  = 2026102002
)

type listFx struct {
	*invFx
	brand, cat string
	clock      time.Time
	listing    *repository.Listing
	catalog    *service.Catalog
	invalidate func(context.Context, []string)
}

func newListFx(t *testing.T) *listFx {
	t.Helper()
	f := &listFx{invFx: newInvFx(t), clock: time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC), invalidate: func(context.Context, []string) {}}
	if err := f.admin.QueryRow(context.Background(), `SELECT brand_id, category_id FROM products WHERE id = $1`, f.product).Scan(&f.brand, &f.cat); err != nil {
		t.Fatal(err)
	}
	return f
}

// wire builds the job and the use cases on the app pool; the clock is f.clock, read at each call.
func (f *listFx) wire() {
	pool := f.appPool("")
	f.listing = repository.NewListing(pool, func(ctx context.Context, ids []string) { f.invalidate(ctx, ids) })
	f.catalog = service.NewCatalog(service.Repositories{Prices: repository.NewPrices(pool), Listing: f.listing}, func() time.Time { return f.clock })
}

func (f *listFx) newProduct(status string, restricted bool, listing any) string {
	id := uuid.NewString()
	f.exec(`INSERT INTO products (id, brand_id, category_id, category_path, status, promotion_restricted, listing_price)
		VALUES ($1, $2, $3, ARRAY[$3]::uuid[], $4, $5, $6)`, id, f.brand, f.cat, status, restricted, listing)
	return id
}

func (f *listFx) skuAt(product string, price int, active bool) string {
	id := uuid.NewString()
	f.exec(`INSERT INTO skus (id, product_id, sku_code, price, weight_grams, is_active) VALUES ($1, $2, $3, $4, 100, $5)`, id, product, id, price, active)
	return id
}

func (f *listFx) schedule(sku string, price int, from, to time.Time) {
	f.exec(`INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source) VALUES ($1, $2, $3, $4, $5, 'CAMPAIGN')`, uuid.NewString(), sku, price, from, to)
}

func (f *listFx) listingPrice(product string) (p *int64) {
	f.t.Helper()
	if err := f.admin.QueryRow(context.Background(), `SELECT listing_price FROM products WHERE id = $1`, product).Scan(&p); err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *listFx) refreshPrices() model.JobRun {
	f.t.Helper()
	run, err := f.listing.RefreshListingPrices(context.Background(), f.clock)
	if err != nil {
		f.t.Fatal(err)
	}
	return run
}

// versions snapshots every row's xmin and xmax of table: any write or row lock changes one of them.
func (f *listFx) versions(table, key string) string {
	f.t.Helper()
	var out string
	if err := f.admin.QueryRow(context.Background(),
		`SELECT COALESCE(string_agg(`+key+`::text || ':' || xmin::text || ':' || xmax::text, ',' ORDER BY `+key+`), '') FROM `+table).Scan(&out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func wantPrice(t *testing.T, name string, got *int64, want int64) {
	t.Helper()
	if got != nil {
		if v := *got; v != want {
			t.Errorf("%s listing_price = %d, want %d", name, v, want)
		}
		return
	}
	t.Errorf("%s listing_price = NULL, want %d", name, want)
}

func TestListingPrices(t *testing.T) {
	f := newListFx(t)
	f.wire()
	ctx, at, h := context.Background(), f.clock, time.Hour
	const old = 777 // every ACTIVE product starts here; no expected price equals it unless the product keeps it

	type fixture struct {
		id     string
		want   int64
		active []string // SKUs with is_active
	}
	var fixtures = map[string]*fixture{}
	add := func(name, status string, restricted bool, initial any, want int64) (*fixture, func(price int, active bool) string) {
		fx := &fixture{id: f.newProduct(status, restricted, initial), want: want}
		fixtures[name] = fx
		return fx, func(price int, active bool) string {
			sku := f.skuAt(fx.id, price, active)
			if active {
				fx.active = append(fx.active, sku)
			}
			return sku
		}
	}
	_, sku := add("regular", "ACTIVE", false, old, 500)
	sku(800, true)
	sku(500, true)
	_, sku = add("active schedule", "ACTIVE", false, old, 700)
	f.schedule(sku(1000, true), 700, at.Add(-h), at.Add(h))
	sku(900, true)
	_, sku = add("future schedule", "ACTIVE", false, old, 1000)
	f.schedule(sku(1000, true), 300, at.Add(h), at.Add(2*h))
	_, sku = add("expired schedule", "ACTIVE", false, old, 1000)
	f.schedule(sku(1000, true), 300, at.Add(-2*h), at.Add(-h))
	_, sku = add("restricted with schedule", "ACTIVE", true, old, 1000)
	f.schedule(sku(1000, true), 200, at.Add(-h), at.Add(h))
	_, sku = add("cheaper inactive SKU", "ACTIVE", false, old, 1000)
	sku(1000, true)
	sku(100, false)
	_, sku = add("draft", "DRAFT", false, nil, 600)
	sku(600, true)
	_, sku = add("no active SKU", "ACTIVE", false, old, old)
	sku(100, false)

	if run := f.refreshPrices(); run.Skipped || run.Unpriced != 2 { // "no active SKU" and the fixture's own SKU-less product
		t.Fatalf("run = %+v, want two unpriced active products", run)
	}
	for name, fx := range fixtures {
		wantPrice(t, name, f.listingPrice(fx.id), fx.want)
		if len(fx.active) == 0 {
			continue
		}
		prices, err := f.catalog.GetPrices(ctx, fx.active) // the one price rule
		if err != nil {
			t.Fatal(err)
		}
		lowest := prices[0].Price
		for _, p := range prices {
			lowest = min(lowest, p.Price)
		}
		wantPrice(t, name+" vs GetPrices", f.listingPrice(fx.id), lowest)
	}

	t.Run("steady state writes nothing", func(t *testing.T) {
		before := f.versions("products", "id")
		if run := f.refreshPrices(); run.Rows != 0 {
			t.Errorf("second run wrote %d rows", run.Rows)
		}
		if f.versions("products", "id") != before {
			t.Error("a steady run wrote or locked product rows")
		}
	})

	t.Run("follows the clock with [start, end) boundaries", func(t *testing.T) {
		p := f.newProduct("ACTIVE", false, old)
		s := f.skuAt(p, 1000, true)
		start, end := at.Add(24*h), at.Add(25*h)
		f.schedule(s, 600, start, end)
		for _, c := range []struct {
			at   time.Time
			want int64
		}{
			{start.Add(-time.Second), 1000}, {start, 600}, {end.Add(-time.Second), 600}, {end, 1000},
		} {
			f.clock = c.at
			if err := f.catalog.RefreshListing(ctx, slog.New(slog.DiscardHandler)); err != nil {
				t.Fatal(err)
			}
			wantPrice(t, "at "+c.at.Format(time.RFC3339), f.listingPrice(p), c.want)
		}
	})

	t.Run("a run while another holds the lock skips", func(t *testing.T) {
		f.clock = at
		p := f.newProduct("ACTIVE", false, old)
		f.skuAt(p, 450, true)
		tx, err := f.admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lockListingPrices); err != nil {
			t.Fatal(err)
		}
		if run := f.refreshPrices(); !run.Skipped {
			t.Errorf("run = %+v, want skipped", run)
		}
		wantPrice(t, "while locked", f.listingPrice(p), old)
		_ = tx.Rollback(ctx)
		if run := f.refreshPrices(); run.Skipped || run.Rows < 1 { // the clock moved back, so the previous test's product changes too
			t.Errorf("run after unlock = %+v", run)
		}
		wantPrice(t, "after unlock", f.listingPrice(p), 450)
	})

	t.Run("changed products lose their cached pages, unchanged keep them", func(t *testing.T) {
		cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
			c, err := cache.Open(url)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Close() })
			f.invalidate = repository.NewCachedProducts(nil, c, slog.New(slog.DiscardHandler)).Invalidate
			defer func() { f.invalidate = func(context.Context, []string) {} }()
			f.clock = at
			changed, same := f.newProduct("ACTIVE", false, old), f.newProduct("ACTIVE", false, 321)
			f.skuAt(changed, 321, true)
			f.skuAt(same, 321, true)
			keys := func(id string) (ks []string) {
				for _, l := range model.SupportedLocales() {
					ks = append(ks, "catalog:product:v1:"+id+":"+string(l))
				}
				return ks
			}
			for _, k := range slices.Concat(keys(changed), keys(same)) {
				if err := c.Set(ctx, k, []byte("{}"), time.Minute); err != nil {
					t.Fatal(err)
				}
			}
			if run := f.refreshPrices(); run.Rows != 1 {
				t.Fatalf("run = %+v, want one changed product", run)
			}
			for id, want := range map[string]bool{changed: false, same: true} {
				for _, k := range keys(id) {
					if _, ok, err := c.Get(ctx, k); ok != want || err != nil {
						t.Errorf("%s cached = %v, %v; want %v", k, ok, err, want)
					}
				}
			}
		})
	})
}

func TestProductStats(t *testing.T) {
	f := newListFx(t)
	f.wire()
	ctx := context.Background()
	now := time.Now()
	f.clock = now
	move := func(sku, reason string, delta int, age time.Duration) {
		f.exec(`INSERT INTO inventory_movements (id, warehouse_id, sku_id, delta, reason, ref_id, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			uuid.NewString(), f.warehouse, sku, delta, reason, uuid.NewString(), now.Add(-age))
	}
	sold := func(p string) (n int) {
		f.t.Helper()
		return f.count(`SELECT sold_count FROM product_stats WHERE product_id = $1`, p)
	}
	day := 24 * time.Hour
	refresh := func() model.JobRun {
		t.Helper()
		run, err := f.listing.RefreshProductStats(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		return run
	}

	window := f.newProduct("ACTIVE", false, 1000)
	move(f.skuAt(window, 1000, true), "SALE", -5, time.Hour)
	s2 := f.skuAt(window, 1000, true)
	move(s2, "SALE", -3, 31*day) // outside the 30 days
	move(s2, "SALE", -2, 29*day)
	move(s2, "EXPIRED_WRITE_OFF", -9, time.Hour)
	returned := f.newProduct("ACTIVE", false, 1000)
	rs := f.skuAt(returned, 1000, true)
	move(rs, "SALE", -4, 40*day)
	move(rs, "RETURN_RESTOCK", 4, time.Hour) // would be -(+4): floored at 0
	quiet := f.newProduct("DRAFT", false, nil)

	if run := refresh(); run.Skipped || run.Rows < 3 {
		t.Fatalf("run = %+v", run)
	}
	for name, c := range map[string]struct {
		p    string
		want int
	}{"sales in the window, write-off ignored": {window, 7}, "return of an old sale floors at 0": {returned, 0}, "no movements": {quiet, 0}} {
		if got := sold(c.p); got != c.want {
			t.Errorf("%s: sold_count = %d, want %d", name, got, c.want)
		}
	}
	if n, p := f.count(`SELECT count(*) FROM products`), f.count(`SELECT count(*) FROM product_stats`); n != p {
		t.Errorf("%d products but %d stats rows", n, p)
	}

	t.Run("a combo's sales count toward its components", func(t *testing.T) {
		comp, other := f.plain(10), f.plain(10) // f.product's SKUs
		combo := f.bundle(map[string]int{comp: 2, other: 1})
		order := newOrder()
		f.reserve(order, line(combo, 3))
		if err := f.inv.Commit(ctx, order); err != nil {
			t.Fatal(err)
		}
		refresh()
		if got := sold(f.product); got != 9 { // 3 × (2 + 1), both components belong to f.product
			t.Errorf("component product sold = %d, want 9", got)
		}
		comboProduct := f.newProduct("ACTIVE", false, 1000)
		f.exec(`UPDATE skus SET product_id = $1 WHERE id = $2`, comboProduct, combo)
		refresh()
		if got := sold(comboProduct); got != 0 {
			t.Errorf("combo product sold = %d, want 0", got)
		}
	})

	t.Run("a category change propagates and a steady state writes nothing", func(t *testing.T) {
		cat := uuid.NewString()
		f.exec(`INSERT INTO categories (id, path) VALUES ($1, ARRAY[$1]::uuid[])`, cat)
		f.exec(`UPDATE products SET category_id = $1 WHERE id = $2`, cat, window)
		if run := refresh(); run.Rows != 1 {
			t.Errorf("run = %+v, want 1 row", run)
		}
		if n := f.count(`SELECT count(*) FROM product_stats WHERE product_id = $1 AND category_id = $2`, window, cat); n != 1 {
			t.Error("category_id not propagated")
		}
		before := f.versions("product_stats", "product_id")
		if run := refresh(); run.Rows != 0 {
			t.Errorf("steady run wrote %d rows", run.Rows)
		}
		if f.versions("product_stats", "product_id") != before { // an upsert's WHERE would still lock the rows
			t.Error("a steady run wrote or locked product_stats rows")
		}
	})

	t.Run("a run while another holds the lock skips", func(t *testing.T) {
		tx, err := f.admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lockProductStats); err != nil {
			t.Fatal(err)
		}
		if run := refresh(); !run.Skipped {
			t.Errorf("run = %+v, want skipped", run)
		}
	})
}

// The point of product_stats: selling does not write products (HOT-update bloat on the table
// every list reads). Every row's xmin changes on a write, so identical snapshots mean no write.
func TestCommitDoesNotWriteProducts(t *testing.T) {
	f := newListFx(t)
	sku := f.plain(100)
	before := f.versions("products", "id")
	if before == "" {
		t.Fatal("no products")
	}
	for range 50 {
		order := newOrder()
		f.reserve(order, line(sku, 1))
		if err := f.inv.Commit(context.Background(), order); err != nil {
			t.Fatal(err)
		}
	}
	if after := f.versions("products", "id"); after != before {
		t.Errorf("products changed: %s -> %s", before, after)
	}
}
