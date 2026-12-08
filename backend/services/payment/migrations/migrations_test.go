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

	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/migrations"
)

// The cluster is set up by the same init script as the dev stack, so roles, ownership and
// default privileges are exactly what migrations meet in dev and production.
const initScript = "../../../../infra/postgres/init/02-service-databases.sh"

func dsn(host, port, user string) string {
	return fmt.Sprintf("postgres://%s:dev_only@%s:%s/payment?sslmode=disable", user, host, port)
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

	db, err := sql.Open("pgx", dsn(host, port, "payment_migrator"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	owner := connect(t, host, port, "payment_migrator")

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n := tables(t, owner); n != 9 {
		t.Errorf("after up: %d tables, want 9 (payments, refunds, provider_callbacks, cod_settlements, cod_settlement_lines + 4 shared)", n)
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
	app := connect(t, host, port, "payment_app")
	const id = "00000000-0000-7000-8000-000000000001"
	if _, err := app.Exec(ctx, `INSERT INTO payments (id, order_id, method, status, amount) VALUES ($1, $1, 'VNPAY', 'PENDING', 1000)`, id); err != nil {
		t.Fatalf("the runtime role must be able to write normal tables: %v", err)
	}
	callback := func(key string, valid bool) error {
		_, err := app.Exec(ctx, `INSERT INTO provider_callbacks (id, provider, dedup_key, payment_id, payload, signature_valid) VALUES (gen_random_uuid(), 'VNPAY', $1, $2, '{}', $3)`, key, id, valid)
		return err
	}
	if err := callback("k:00", true); err != nil {
		t.Fatalf("a callback: %v", err)
	}
	if err := callback("k:00", false); err != nil || callback("k:00", false) != nil {
		t.Errorf("callbacks with a bad signature never collide: %v", err)
	}
	for _, tc := range []struct{ name, sql, code string }{
		{"the same valid callback twice", `INSERT INTO provider_callbacks (id, provider, dedup_key, payload, signature_valid) VALUES (gen_random_uuid(), 'VNPAY', 'k:00', '{}', true)`, "23505"},
		{"deleting a callback", `DELETE FROM provider_callbacks`, "42501"},
		{"deleting a COD statement", `DELETE FROM cod_settlements`, "42501"},
		{"changing a COD statement", `UPDATE cod_settlements SET total_amount = 0`, "42501"},
		{"changing a COD line", `UPDATE cod_settlement_lines SET amount = 0`, "42501"},
		{"changing the audit log", `UPDATE admin_audit_log SET action = 'x'`, "42501"},
		{"a refund above what was paid", `UPDATE payments SET refunded_total = 2000`, "23514"},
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
