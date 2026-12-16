package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

// newDB starts a real Postgres with user's desired schema (the same files the migrations are
// generated from — infra/scripts/schema.sh keeps the two equal).
func newDB(t *testing.T) *pgx.Conn {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	schema, err := filepath.Glob("../../services/user/schema/*.sql")
	if err != nil || len(schema) == 0 {
		t.Fatalf("no schema files: %v", err)
	}
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.WithDatabase("user"),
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

func count(t *testing.T, conn *pgx.Conn, sql string) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// The database itself is the judge: every generated row must satisfy the real schema's CHECKs,
// foreign keys and unique indexes, and a second run must add nothing.
func TestSeedFillsTheSchemaAndIsIdempotent(t *testing.T) {
	conn := newDB(t)
	ctx := context.Background()
	ds, err := generate(1, 400)
	if err != nil {
		t.Fatal(err)
	}
	for run := 1; run <= 2; run++ {
		if err := seed(ctx, conn, ds); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
	}
	for what, tc := range map[string]struct {
		sql  string
		want int
	}{
		"divisions":                       {`SELECT count(*) FROM admin_divisions`, len(ds.Divisions)},
		"users":                           {`SELECT count(*) FROM users`, len(ds.Users)},
		"roles":                           {`SELECT count(*) FROM user_roles`, len(ds.Roles)},
		"children":                        {`SELECT count(*) FROM children`, len(ds.Children)},
		"addresses":                       {`SELECT count(*) FROM addresses`, len(ds.Addresses)},
		"consents":                        {`SELECT count(*) FROM user_consents`, len(ds.Consents)},
		"notifications":                   {`SELECT count(*) FROM notification_preferences`, len(ds.Prefs)},
		"deleted users":                   {`SELECT count(*) FROM users WHERE status = 'DELETED'`, deletedUsers(ds)},
		"default addresses, one per user": {`SELECT count(*) FROM (SELECT user_id FROM addresses WHERE is_default GROUP BY user_id HAVING count(*) > 1) x`, 0},
	} {
		if got := count(t, conn, tc.sql); got != tc.want {
			t.Errorf("%s: %d, want %d", what, got, tc.want)
		}
	}
	// "latest row per purpose wins" is how consent is read (database-design.html §3)
	if n := count(t, conn, `SELECT count(*) FROM (SELECT DISTINCT ON (user_id, purpose) user_id FROM user_consents ORDER BY user_id, purpose, created_at DESC) x`); n == 0 {
		t.Error("no consent can be read back")
	}
}

func deletedUsers(ds dataset) int {
	n := 0
	for _, u := range ds.Users {
		if u.Status == "DELETED" {
			n++
		}
	}
	return n
}
