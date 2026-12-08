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

	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/migrations"
)

// The cluster is set up by the same init script as the dev stack, so roles, ownership and
// default privileges are exactly what migrations meet in dev and production.
const initScript = "../../../../infra/postgres/init/02-service-databases.sh"

func dsn(host, port, user string) string {
	return fmt.Sprintf("postgres://%s:dev_only@%s:%s/notification?sslmode=disable", user, host, port)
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

	db, err := sql.Open("pgx", dsn(host, port, "notification_migrator"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	owner := connect(t, host, port, "notification_migrator")

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n := tables(t, owner); n != 3 {
		t.Errorf("after up: %d tables, want 3 (notifications, processed_events, failed_events)", n)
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

	// The constraints and the privileges, run as the runtime role over a real login.
	app := connect(t, host, port, "notification_app")
	const id = "00000000-0000-7000-8000-000000000001"
	insert := func(event, template, channel, status string) string {
		return `INSERT INTO notifications (id, event_id, order_id, template_key, channel, status) VALUES (gen_random_uuid(), '` + event + `', '` + id + `', '` + template + `', '` + channel + `', '` + status + `')`
	}
	if _, err := app.Exec(ctx, insert(id, "order_confirmed", "ZNS", "QUEUED")); err != nil {
		t.Fatalf("the runtime role must be able to write: %v", err)
	}
	for _, tc := range []struct{ name, sql, code string }{
		{"the same event and kind twice", insert(id, "order_confirmed", "ZNS", "QUEUED"), "23505"},
		{"a template nobody knows", insert(id, "order_shipped", "ZNS", "QUEUED"), "23514"},
		{"a channel nobody has", insert(id, "order_cancelled", "SMS", "QUEUED"), "23514"},
		{"a status nobody has", insert(id, "order_cancelled", "ZNS", "LOST"), "23514"},
		{"an error text that could hold a phone number and more", `UPDATE notifications SET last_error = repeat('x', 101)`, "23514"},
		{"deleting a message", `DELETE FROM notifications`, "42501"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := app.Exec(ctx, tc.sql)
			var pe *pgconn.PgError
			if !errors.As(err, &pe) || pe.Code != tc.code {
				t.Errorf("error = %v, want SQLSTATE %s", err, tc.code)
			}
		})
	}
	for _, q := range []string{`UPDATE notifications SET status = 'SENT'`, `DELETE FROM processed_events`} {
		if _, err := app.Exec(ctx, q); err != nil {
			t.Errorf("%s must be allowed: %v", q, err)
		}
	}
}
