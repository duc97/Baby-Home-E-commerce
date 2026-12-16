package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

// newDB starts a real Postgres with catalog's desired schema (the same files the migrations
// are generated from — infra/scripts/schema.sh keeps the two equal).
func newDB(t *testing.T) *pgx.Conn {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	schema, err := filepath.Glob("../../services/catalog/schema/*.sql")
	if err != nil || len(schema) == 0 {
		t.Fatalf("no schema files: %v", err)
	}
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.WithDatabase("catalog"),
		tcpostgres.WithInitScripts(schema...), tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(ctx) })
	return conn
}

// crawledFixture is a tiny stand-in for seed/crawled/: synthetic text, a fake image file.
func crawledFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "images", "p1"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "images", "p1", "1.webp"), []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	db := `{"p1": {"description": "Mô tả thử nghiệm.", "files": ["images/p1/1.webp"]}}`
	if err := os.WriteFile(filepath.Join(dir, "products.json"), []byte(db), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func count(t *testing.T, conn *pgx.Conn, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestSeed(t *testing.T) {
	conn := newDB(t)
	ctx := context.Background()
	src, err := loadSources(sourcesPath)
	if err != nil {
		t.Fatal(err)
	}
	extras, err := loadCrawled(crawledFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC)
	// The second run has no crawled extras and must change nothing: no duplicate rows, no
	// version bump, no wiped descriptions.
	for run, ex := range []map[string]extra{extras, {}} {
		if err := seed(ctx, conn, src, ex, now); err != nil {
			t.Fatalf("run %d: %v", run+1, err)
		}
	}

	// B2.2 "Xong khi": the 12 frontend ids, each with a vi and an en translation, different slugs.
	frontend := make([]string, 0, 12)
	for _, k := range []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7", "p8", "p9", "p10", "p11", "p12"} {
		frontend = append(frontend, seedID("product", k))
	}
	if n := count(t, conn, `
		SELECT count(*) FROM products p
		JOIN product_translations vi ON vi.product_id = p.id AND vi.locale = 'vi'
		JOIN product_translations en ON en.product_id = p.id AND en.locale = 'en'
		WHERE p.id = ANY($1::uuid[]) AND p.status = 'ACTIVE' AND vi.slug <> en.slug`, frontend); n != 12 {
		t.Errorf("%d of the 12 frontend products have vi + en with distinct slugs", n)
	}

	for what, tc := range map[string]struct {
		sql  string
		want int
	}{
		"products":                        {`SELECT count(*) FROM products`, len(src.Products)},
		"version untouched by the re-run": {`SELECT count(*) FROM products WHERE version = 0`, len(src.Products)},
		"translations":                    {`SELECT count(*) FROM product_translations`, 2 * len(src.Products)},
		"skus":                            {`SELECT count(*) FROM skus`, len(src.Products)},
		"categories":                      {`SELECT count(*) FROM category_translations`, 2 * len(src.Categories)},
		"one default warehouse":           {`SELECT count(*) FROM warehouses WHERE is_default`, 1},
		"inventory rows":                  {`SELECT count(*) FROM inventory`, len(src.Products)},
		// one receipt per SKU even after two runs: the ledger's once-key held
		"receipts": {`SELECT count(*) FROM inventory_movements WHERE reason = 'PURCHASE_RECEIPT'`, len(src.Products)},
		// on_hand = SUM(lots) = SUM(movements) (database-design.html: the reconciliation job's invariant)
		"inventory consistent": {`
			SELECT count(*) FROM inventory i
			WHERE i.on_hand = (SELECT sum(on_hand) FROM inventory_lots l WHERE l.sku_id = i.sku_id AND l.warehouse_id = i.warehouse_id)
			  AND i.on_hand = (SELECT sum(delta) FROM inventory_movements m WHERE m.sku_id = i.sku_id AND m.warehouse_id = i.warehouse_id)`, len(src.Products)},
		"listing price = SKU price": {`
			SELECT count(*) FROM products p JOIN skus s ON s.product_id = p.id WHERE p.listing_price = s.price`, len(src.Products)},
		"category path matches parents": {`
			SELECT count(*) FROM products p JOIN categories c ON c.id = p.category_id WHERE p.category_path = c.path`, len(src.Products)},
		// milk and food carry an expiry date, toys and clothes do not
		"lots with expiry":   {`SELECT count(*) FROM inventory_lots WHERE expires_on IS NOT NULL`, src.withShelfLife()},
		"restricted formula": {`SELECT count(*) FROM products WHERE promotion_restricted AND id = $1`, 1},
	} {
		args := []any{}
		if what == "restricted formula" {
			args = append(args, seedID("product", "p1"))
		}
		if got := count(t, conn, tc.sql, args...); got != tc.want {
			t.Errorf("%s: got %d, want %d", what, got, tc.want)
		}
	}

	var lotExpiry time.Time
	if err := conn.QueryRow(ctx, `SELECT expires_on FROM inventory_lots WHERE sku_id = $1`, seedID("sku", "p1")).Scan(&lotExpiry); err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2028, 4, 2, 0, 0, 0, 0, time.UTC); !lotExpiry.Equal(want) { // 18 months shelf life
		t.Errorf("p1 lot expires %v, want %v", lotExpiry, want)
	}

	var key, desc string
	if err := conn.QueryRow(ctx, `
		SELECT i.storage_key, t.description FROM product_images i
		JOIN product_translations t ON t.product_id = i.product_id AND t.locale = 'vi'
		WHERE i.product_id = $1`, seedID("product", "p1")).Scan(&key, &desc); err != nil {
		t.Fatal(err)
	}
	if key != "products/p1/1.webp" || desc != "Mô tả thử nghiệm." {
		t.Errorf("crawled extras not applied: image %q, description %q", key, desc)
	}
}
