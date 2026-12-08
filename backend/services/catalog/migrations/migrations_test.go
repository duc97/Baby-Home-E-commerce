package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver "pgx" for goose
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/migrations"
)

// The cluster is set up by the same init script as the dev stack, so roles, ownership and
// default privileges are exactly what migrations meet in dev and production.
const initScript = "../../../../infra/postgres/init/02-service-databases.sh"

type cluster struct {
	host, port string
}

func (c cluster) dsn(user string) string {
	return fmt.Sprintf("postgres://%s:dev_only@%s:%s/catalog?sslmode=disable", user, c.host, c.port)
}

func startCluster(t *testing.T) cluster {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.WithInitScripts(initScript), testcontainers.WithEnv(map[string]string{"DEV_DB_PASSWORD": "dev_only"}), tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	host, err := c.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := c.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatal(err)
	}
	return cluster{host: host, port: port.Port()}
}

func provider(t *testing.T, cl cluster) *goose.Provider {
	t.Helper()
	db, err := sql.Open("pgx", cl.dsn("catalog_migrator"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func connect(t *testing.T, cl cluster, user string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), cl.dsn(user))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func tables(t *testing.T, conn *pgx.Conn) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(context.Background(),
		"SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'goose_db_version'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// B2.1: `goose up` then `goose down` without errors — and up again, which proves Down
// really removed everything Up created.
func TestMigrationsGoUpDownAndUpAgain(t *testing.T) {
	cl := startCluster(t)
	p := provider(t, cl)
	ctx := context.Background()
	owner := connect(t, cl, "catalog_migrator")

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n := tables(t, owner); n != 29 {
		t.Errorf("after up: %d tables, want 29 (25 catalog + 4 shared)", n)
	}
	if _, err := p.DownTo(ctx, 0); err != nil {
		t.Fatalf("down to 0: %v", err)
	}
	if n := tables(t, owner); n != 0 {
		t.Errorf("after down: %d tables left, want 0", n)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// fixture creates one product with one option ("Size": 800g) and one SKU, plus a second
// option on the same product whose value must not be attachable as a "Size".
const fixture = `
INSERT INTO brands (id, name, slug) VALUES ('00000000-0000-7000-8000-000000000001', 'B', 'b');
INSERT INTO categories (id, path) VALUES ('00000000-0000-7000-8000-000000000002', ARRAY['00000000-0000-7000-8000-000000000002']::uuid[]);
INSERT INTO products (id, brand_id, category_id, category_path) VALUES
  ('00000000-0000-7000-8000-000000000003', '00000000-0000-7000-8000-000000000001',
   '00000000-0000-7000-8000-000000000002', ARRAY['00000000-0000-7000-8000-000000000002']::uuid[]);
INSERT INTO product_translations (product_id, locale, name, slug) VALUES
  ('00000000-0000-7000-8000-000000000003', 'vi', 'Sữa', 'sua');
INSERT INTO product_options (id, product_id, position, names) VALUES
  ('00000000-0000-7000-8000-000000000010', '00000000-0000-7000-8000-000000000003', 1, '{"vi":"Dung tích"}'),
  ('00000000-0000-7000-8000-000000000011', '00000000-0000-7000-8000-000000000003', 2, '{"vi":"Màu"}');
INSERT INTO option_values (id, option_id, position, labels) VALUES
  ('00000000-0000-7000-8000-000000000020', '00000000-0000-7000-8000-000000000010', 1, '{"vi":"800g"}');
INSERT INTO skus (id, product_id, sku_code, price, weight_grams) VALUES
  ('00000000-0000-7000-8000-000000000030', '00000000-0000-7000-8000-000000000003', 'SUA-800', 589000, 900);
INSERT INTO warehouses (id, code, name, province_code, is_default) VALUES
  ('00000000-0000-7000-8000-000000000040', 'HN-01', 'Hà Nội', '01', true);
INSERT INTO inventory (warehouse_id, sku_id, on_hand) VALUES
  ('00000000-0000-7000-8000-000000000040', '00000000-0000-7000-8000-000000000030', 10);
INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source) VALUES
  ('00000000-0000-7000-8000-000000000050', '00000000-0000-7000-8000-000000000030', 499000,
   '2026-11-11 00:00+07', '2026-11-12 00:00+07', 'FLASH_SALE');
INSERT INTO inventory_movements (id, warehouse_id, sku_id, delta, reason, ref_id) VALUES
  ('00000000-0000-7000-8000-000000000060', '00000000-0000-7000-8000-000000000040',
   '00000000-0000-7000-8000-000000000030', 10, 'PURCHASE_RECEIPT', '00000000-0000-7000-8000-000000000061');
`

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// B2.1's constraint checks, run as the runtime role (catalog_app) over a real login.
func TestTheDatabaseRejectsInvalidData(t *testing.T) {
	cl := startCluster(t)
	if _, err := provider(t, cl).Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	app := connect(t, cl, "catalog_app")
	ctx := context.Background()
	if _, err := app.Exec(ctx, fixture); err != nil {
		t.Fatalf("the runtime role must be able to write normal tables: %v", err)
	}

	for _, tc := range []struct {
		name, sql, code string
	}{
		{"same slug twice in one locale", `INSERT INTO products (id, brand_id, category_id, category_path) VALUES ('00000000-0000-7000-8000-000000000004',
			'00000000-0000-7000-8000-000000000001', '00000000-0000-7000-8000-000000000002', ARRAY['00000000-0000-7000-8000-000000000002']::uuid[]);
			INSERT INTO product_translations (product_id, locale, name, slug) VALUES ('00000000-0000-7000-8000-000000000004', 'vi', 'Sữa 2', 'sua')`,
			"23505"}, // unique_violation
		{"reserving more than is on hand", `UPDATE inventory SET reserved = on_hand + 1`, "23514"}, // check_violation
		{"a Size SKU given a value of the Color option", `INSERT INTO sku_option_values (sku_id, option_id, value_id) VALUES
			('00000000-0000-7000-8000-000000000030', '00000000-0000-7000-8000-000000000011', '00000000-0000-7000-8000-000000000020')`,
			"23503"}, // foreign_key_violation (composite FK)
		{"two overlapping price schedules for one SKU", `INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source) VALUES
			('00000000-0000-7000-8000-000000000051', '00000000-0000-7000-8000-000000000030', 450000,
			 '2026-11-11 12:00+07', '2026-11-11 18:00+07', 'CAMPAIGN')`,
			"23P01"}, // exclusion_violation
		{"rewriting the inventory ledger", `UPDATE inventory_movements SET delta = 999`, "42501"}, // insufficient_privilege
		{"deleting from the inventory ledger", `DELETE FROM inventory_movements`, "42501"},        // insufficient_privilege
		{"deleting price history", `DELETE FROM sku_price_history`, "42501"},                      // insufficient_privilege
		{"rewriting the admin audit log", `UPDATE admin_audit_log SET action = 'x'`, "42501"},     // insufficient_privilege
		{"deleting from the admin audit log", `DELETE FROM admin_audit_log`, "42501"},             // insufficient_privilege
		{"deleting a review", `DELETE FROM reviews`, "42501"},                                     // insufficient_privilege
		{"rewriting a review's rating", `UPDATE reviews SET rating = 5`, "42501"},                 // insufficient_privilege
		{"rewriting a review's text", `UPDATE reviews SET body = 'x'`, "42501"},                   // insufficient_privilege
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := app.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			_, err = tx.Exec(ctx, tc.sql)
			if got := pgCode(err); got != tc.code {
				t.Errorf("SQLSTATE = %q (%v), want %s", got, err, tc.code)
			}
		})
	}

	// Control: the REVOKE is targeted — ordinary tables stay writable for the runtime role, and so are a review's moderation and author.
	if _, err := app.Exec(ctx, `UPDATE reviews SET status = 'PUBLISHED', published_at = now(), user_id = NULL, display_name = 'Khách hàng'`); err != nil {
		t.Errorf("runtime role cannot moderate or anonymise a review: %v", err)
	}
	if _, err := app.Exec(ctx, `UPDATE inventory SET reserved = 1`); err != nil {
		t.Errorf("runtime role cannot update inventory: %v", err)
	}
}
