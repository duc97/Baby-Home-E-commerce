package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver "pgx" for goose
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/migrations"
)

// The cluster is set up by the same init script as the dev stack, so roles, ownership and
// default privileges are exactly what migrations meet in dev and production.
const initScript = "../../../../infra/postgres/init/02-service-databases.sh"

func dsn(host, port, user string) string {
	return fmt.Sprintf("postgres://%s:dev_only@%s:%s/config?sslmode=disable", user, host, port)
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

	db, err := sql.Open("pgx", dsn(host, port, "config_migrator"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	owner := connect(t, host, port, "config_migrator")

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n := tables(t, owner); n != 6 {
		t.Errorf("after up: %d tables, want 6 (config_versions, config_heads, config_applied, config_devices, outbox, admin_audit_log)", n)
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
	app := connect(t, host, port, "config_app")
	const id = "00000000-0000-7000-8000-000000000001"
	for _, q := range []string{
		`INSERT INTO config_versions (scope_id, version, schema_version, payload, created_by) VALUES ('site-a', 1, 1, '{"fps": 10}', '` + id + `')`,
		`INSERT INTO config_heads (scope_id, version) VALUES ('site-a', 1)`,
		`UPDATE config_heads SET version = 1`,
		`INSERT INTO config_applied (device_id, scope_id, version, schema_max, status) VALUES ('dev-1', 'site-a', 1, 1, 'applied')`,
		`DELETE FROM config_applied`,
		`INSERT INTO config_devices (device_id, scope_id, token_hash) VALUES ('dev-1', 'site-a', '\x` + strings.Repeat("00", 32) + `')`,
		`UPDATE config_devices SET revoked_at = now()`,
		`INSERT INTO admin_audit_log (id, actor_user_id, action, entity_type, entity_id) VALUES ('` + id + `', '` + id + `', 'config.put', 'config_scope', 'site-a')`,
		`INSERT INTO outbox (id, aggregate_type, aggregate_id, event_type, payload) VALUES ('` + id + `', 'config_scope', '` + id + `', 'config.changed', '\x00')`,
	} {
		if _, err := app.Exec(ctx, q); err != nil {
			t.Fatalf("the runtime role must be able to write: %s: %v", q, err)
		}
	}
	for _, tc := range []struct{ name, sql, code string }{
		{"a scope id with a capital", `INSERT INTO config_versions (scope_id, version, schema_version, payload, created_by) VALUES ('Site-A', 1, 1, '{}', '` + id + `')`, "23514"},
		{"a scope id that starts with a hyphen", `INSERT INTO config_versions (scope_id, version, schema_version, payload, created_by) VALUES ('-a', 1, 1, '{}', '` + id + `')`, "23514"},
		{"a version of 0", `INSERT INTO config_versions (scope_id, version, schema_version, payload, created_by) VALUES ('site-b', 0, 1, '{}', '` + id + `')`, "23514"},
		{"a schema version of 0", `INSERT INTO config_versions (scope_id, version, schema_version, payload, created_by) VALUES ('site-b', 1, 0, '{}', '` + id + `')`, "23514"},
		{"a payload that is not an object", `INSERT INTO config_versions (scope_id, version, schema_version, payload, created_by) VALUES ('site-b', 1, 1, '[]', '` + id + `')`, "23514"},
		{"a payload over 1 MiB", `INSERT INTO config_versions (scope_id, version, schema_version, payload, created_by) VALUES ('site-b', 1, 1, jsonb_build_object('k', repeat('x', 1100000)), '` + id + `')`, "23514"},
		{"the same version twice", `INSERT INTO config_versions (scope_id, version, schema_version, payload, created_by) VALUES ('site-a', 1, 1, '{}', '` + id + `')`, "23505"},
		{"a head on a version that does not exist", `INSERT INTO config_heads (scope_id, version) VALUES ('site-z', 1)`, "23503"},
		{"a report on a version that does not exist", `INSERT INTO config_applied (device_id, scope_id, version, schema_max, status) VALUES ('dev-2', 'site-a', 9, 1, 'applied')`, "23503"},
		{"an unknown status", `INSERT INTO config_applied (device_id, scope_id, version, schema_max, status) VALUES ('dev-2', 'site-a', 1, 1, 'ok')`, "23514"},
		{"updating a version", `UPDATE config_versions SET comment = 'x'`, "42501"},
		{"deleting a version", `DELETE FROM config_versions`, "42501"},
		{"deleting a head", `DELETE FROM config_heads`, "42501"},
		{"a token hash of the wrong length", `INSERT INTO config_devices (device_id, scope_id, token_hash) VALUES ('dev-2', 'site-a', '\x00')`, "23514"},
		{"changing a device's token", `UPDATE config_devices SET token_hash = '\x` + strings.Repeat("11", 32) + `'`, "42501"},
		{"moving a device to another scope", `UPDATE config_devices SET scope_id = 'site-b'`, "42501"},
		{"renaming a device", `UPDATE config_devices SET device_id = 'dev-9'`, "42501"},
		{"removing a device", `DELETE FROM config_devices`, "42501"},
		{"updating the audit log", `UPDATE admin_audit_log SET action = 'x'`, "42501"},
		{"deleting from the audit log", `DELETE FROM admin_audit_log`, "42501"},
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
