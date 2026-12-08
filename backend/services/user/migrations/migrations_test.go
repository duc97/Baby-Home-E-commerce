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

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/migrations"
)

// The cluster is set up by the same init script as the dev stack, so roles, ownership and
// default privileges are exactly what migrations meet in dev and production.
const initScript = "../../../../infra/postgres/init/02-service-databases.sh"

type cluster struct {
	host, port string
}

func (c cluster) dsn(user string) string {
	return fmt.Sprintf("postgres://%s:dev_only@%s:%s/user?sslmode=disable", user, c.host, c.port)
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
	db, err := sql.Open("pgx", cl.dsn("user_migrator"))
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

// `goose up` then `goose down` without errors — and up again, which proves Down really
// removed everything Up created.
func TestMigrationsGoUpDownAndUpAgain(t *testing.T) {
	cl := startCluster(t)
	p := provider(t, cl)
	ctx := context.Background()
	owner := connect(t, cl, "user_migrator")

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n := tables(t, owner); n != 15 {
		t.Errorf("after up: %d tables, want 15 (11 user + 4 shared)", n)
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

// Two provinces with one ward each, and an active user with an address in the first.
const fixture = `
INSERT INTO admin_divisions (code, name, level, parent_code, effective_from) VALUES
  ('P1', 'Province one', 'PROVINCE', NULL, '2025-07-01'),
  ('P2', 'Province two', 'PROVINCE', NULL, '2025-07-01'),
  ('W1', 'Ward one', 'WARD', 'P1', '2025-07-01'),
  ('W2', 'Ward two', 'WARD', 'P2', '2025-07-01');
INSERT INTO users (id, phone_e164, full_name, province_code, status) VALUES
  ('00000000-0000-7000-8000-000000000001', '+84100000001', 'Nguyễn Văn A', 'P1', 'ACTIVE');
INSERT INTO addresses (id, user_id, label, recipient_name, phone_e164, province_code, ward_code, street_line, is_default) VALUES
  ('00000000-0000-7000-8000-000000000010', '00000000-0000-7000-8000-000000000001', 'Nhà', 'Nguyễn Văn A', '+84100000001', 'P1', 'W1', 'Số 1', true);
INSERT INTO user_consents (id, user_id, purpose, granted, policy_version, source) VALUES
  ('00000000-0000-7000-8000-000000000020', '00000000-0000-7000-8000-000000000001', 'TERMS', true, '2026-09-01', 'WEB');
`

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// The constraints that protect personal data, run as the runtime role (user_app) over a real login.
func TestTheDatabaseRejectsInvalidData(t *testing.T) {
	cl := startCluster(t)
	if _, err := provider(t, cl).Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	app := connect(t, cl, "user_app")
	ctx := context.Background()
	if _, err := app.Exec(ctx, fixture); err != nil {
		t.Fatalf("the runtime role must be able to write normal tables: %v", err)
	}

	for _, tc := range []struct {
		name, sql, code string
	}{
		{"an active user without a phone", `INSERT INTO users (id, status) VALUES ('00000000-0000-7000-8000-000000000002', 'ACTIVE')`, "23514"},
		{"a deleted user that still holds personal data", `INSERT INTO users (id, status, deleted_at, full_name)
			VALUES ('00000000-0000-7000-8000-000000000002', 'DELETED', now(), 'Còn tên')`, "23514"},
		{"the same phone twice", `INSERT INTO users (id, phone_e164) VALUES ('00000000-0000-7000-8000-000000000002', '+84100000001')`, "23505"},
		{"a second default address", `INSERT INTO addresses (id, user_id, label, recipient_name, phone_e164, province_code, ward_code, street_line, is_default)
			VALUES ('00000000-0000-7000-8000-000000000011', '00000000-0000-7000-8000-000000000001', 'Khác', 'A', '+84100000001', 'P1', 'W1', 'Số 2', true)`, "23505"},
		{"a ward of another province", `INSERT INTO addresses (id, user_id, label, recipient_name, phone_e164, province_code, ward_code, street_line)
			VALUES ('00000000-0000-7000-8000-000000000011', '00000000-0000-7000-8000-000000000001', 'Khác', 'A', '+84100000001', 'P1', 'W2', 'Số 2')`, "23503"},
		{"a ward given as the province", `INSERT INTO addresses (id, user_id, label, recipient_name, phone_e164, province_code, ward_code, street_line)
			VALUES ('00000000-0000-7000-8000-000000000011', '00000000-0000-7000-8000-000000000001', 'Khác', 'A', '+84100000001', 'W1', 'W1', 'Số 2')`, "23503"},
		{"a birth month that is not the first of the month", `INSERT INTO children (id, user_id, nickname, birth_month)
			VALUES ('00000000-0000-7000-8000-000000000030', '00000000-0000-7000-8000-000000000001', 'Bé Sóc', '2025-03-15')`, "23514"},
		{"rewriting a consent", `UPDATE user_consents SET granted = false`, "42501"},
		{"deleting a consent", `DELETE FROM user_consents`, "42501"},
		{"rewriting the admin audit log", `UPDATE admin_audit_log SET action = 'x'`, "42501"},
		{"deleting from the admin audit log", `DELETE FROM admin_audit_log`, "42501"},
		// ON DELETE CASCADE runs with the owner's rights: deleting the user would erase the consent
		// evidence the runtime role may not delete directly. Accounts are closed by status instead.
		{"hard-deleting a user (it would cascade to the consents)", `DELETE FROM users`, "42501"},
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

	// Control: the REVOKE is targeted — ordinary tables stay writable, and a consent can be added.
	if _, err := app.Exec(ctx, `UPDATE users SET full_name = 'Đã đổi'`); err != nil {
		t.Errorf("runtime role cannot update users: %v", err)
	}
	if _, err := app.Exec(ctx, `INSERT INTO user_consents (id, user_id, purpose, granted, policy_version, source)
		VALUES ('00000000-0000-7000-8000-000000000021', '00000000-0000-7000-8000-000000000001', 'MARKETING', false, '2026-09-01', 'IOS')`); err != nil {
		t.Errorf("runtime role cannot append a consent: %v", err)
	}
}
