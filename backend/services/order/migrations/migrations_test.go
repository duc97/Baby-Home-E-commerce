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

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/migrations"
)

// The cluster is set up by the same init script as the dev stack, so roles, ownership and
// default privileges are exactly what migrations meet in dev and production.
const initScript = "../../../../infra/postgres/init/02-service-databases.sh"

func dsn(host, port, user string) string {
	return fmt.Sprintf("postgres://%s:dev_only@%s:%s/order?sslmode=disable", user, host, port)
}

func connect(t *testing.T, host, port, user string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), dsn(host, port, user))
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

func TestMigrationsGoUpDownAndUpAgainAndTheDatabaseRejectsInvalidData(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.WithInitScripts(initScript), testcontainers.WithEnv(map[string]string{"DEV_DB_PASSWORD": "dev_only"}), tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	host, _ := c.Host(ctx)
	mapped, err := c.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatal(err)
	}
	port := mapped.Port()

	db, err := sql.Open("pgx", dsn(host, port, "order_migrator"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	owner := connect(t, host, port, "order_migrator")

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n := tables(t, owner); n != 22 {
		t.Errorf("after up: %d tables, want 22 (4 order + 6 promotion + 3 flash sale + 3 loyalty + 2 shipping + 4 shared)", n)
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

	// The constraints, run as the runtime role over a real login.
	app := connect(t, host, port, "order_app")
	const id = "00000000-0000-7000-8000-000000000001"
	order := func(extra string) string {
		return `INSERT INTO orders (id, order_number, status, payment_method, subtotal, total, ship_recipient_name, ship_phone_e164, ship_province_code, ship_ward_code, ship_street_line, ship_address_text, locale` + extra
	}
	const ship = `, 'A', '+84912345678', 'P', 'W', 's', 't', 'vi')`
	if _, err := app.Exec(ctx, order(`) VALUES ('`+id+`', 'NB-AAAAAAAA', 'PENDING_PAYMENT', 'COD', 1000, 1000`+ship)); err != nil {
		t.Fatalf("the runtime role must be able to write normal tables: %v", err)
	}
	if _, err := app.Exec(ctx, `INSERT INTO order_status_history (id, order_id, to_status, actor) VALUES ($1, $1, 'PENDING_PAYMENT', 'system:saga')`, id); err != nil {
		t.Fatalf("the runtime role must be able to append history: %v", err)
	}
	voucher := func(vals string) string {
		return `INSERT INTO vouchers (id, code, kind, value, max_discount, starts_at, ends_at) VALUES ('` + id + `', ` + vals + `, now(), now() + interval '1 day')`
	}
	for _, tc := range []struct{ name, sql, code string }{
		{"a total that is not the sum of its parts", order(`) VALUES ('` + id + `', 'NB-BBBBBBBB', 'PENDING_PAYMENT', 'COD', 1000, 999` + ship), "23514"},
		{"a zero total paid by COD", order(`) VALUES ('` + id + `', 'NB-BBBBBBBB', 'PENDING_PAYMENT', 'COD', 1000, 0` + ship), "23514"},
		{"the same order number twice", order(`) VALUES ('00000000-0000-7000-8000-000000000002', 'NB-AAAAAAAA', 'PENDING_PAYMENT', 'COD', 1000, 1000` + ship), "23505"},
		{"a line of a missing order", `INSERT INTO order_items (order_id, line_no, sku_id, product_id, product_name, sku_code, unit_price, qty, line_total, promotion_restricted) VALUES ('00000000-0000-7000-8000-000000000009', 1, '` + id + `', '` + id + `', 'n', 'c', 1, 1, 1, false)`, "23503"},
		{"a voucher code in lower case", voucher(`'save10', 'FIXED', 1000, NULL`), "23514"},
		{"a voucher of 150 percent", voucher(`'SAVE150', 'PERCENT', 15000, 100`), "23514"},
		{"a milk line with a voucher discount", `INSERT INTO order_items (order_id, line_no, sku_id, product_id, product_name, sku_code, unit_price, qty, line_voucher_discount, line_total, promotion_restricted) VALUES ('` + id + `', 1, '` + id + `', '` + id + `', 'n', 'c', 100, 1, 10, 90, true)`, "23514"},
		{"rewriting the status history", `UPDATE order_status_history SET actor = 'x'`, "42501"},
		{"rewriting the admin audit log", `UPDATE admin_audit_log SET action = 'x'`, "42501"},
		{"rewriting the points ledger", `UPDATE loyalty_ledger SET note = 'x'`, "42501"},
		{"deleting a shipment", `DELETE FROM shipments`, "42501"},
		{"rewriting what a shipment collects", `UPDATE shipments SET cod_amount = 1`, "42501"},
		{"rewriting a shipment event", `UPDATE shipment_events SET status = 'x'`, "42501"},
		{"deleting a shipment event", `DELETE FROM shipment_events`, "42501"},
		{"a second live shipment for an order", `INSERT INTO shipments (id, order_id, carrier, tracking_code, status, fee, weight_grams) VALUES ('00000000-0000-7000-8000-0000000000a1', '` + id + `', 'GHN', 'T1', 'CREATED', 0, 1), ('00000000-0000-7000-8000-0000000000a2', '` + id + `', 'GHN', 'T2', 'CREATED', 0, 1)`, "23505"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := app.Exec(ctx, tc.sql)
			var pe *pgconn.PgError
			if !errors.As(err, &pe) || pe.Code != tc.code {
				t.Errorf("error = %v, want SQLSTATE %s", err, tc.code)
			}
		})
	}
}
