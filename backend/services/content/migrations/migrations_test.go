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

	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/migrations"
)

// The cluster is set up by the same init script as the dev stack, so roles, ownership and
// default privileges are exactly what migrations meet in dev and production.
const initScript = "../../../../infra/postgres/init/02-service-databases.sh"

func dsn(host, port, user string) string {
	return fmt.Sprintf("postgres://%s:dev_only@%s:%s/content?sslmode=disable", user, host, port)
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

	db, err := sql.Open("pgx", dsn(host, port, "content_migrator"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	owner := connect(t, host, port, "content_migrator")

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n := tables(t, owner); n != 7 {
		t.Errorf("after up: %d tables, want 7 (authors, articles, article_translations, article_slug_history, tags, article_tags, admin_audit_log)", n)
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
	app := connect(t, host, port, "content_app")
	const id = "00000000-0000-7000-8000-000000000001"
	for _, q := range []string{
		`INSERT INTO authors (id, name) VALUES ('` + id + `', 'Bác sĩ A')`,
		`INSERT INTO articles (id, author_id, read_minutes) VALUES ('` + id + `', '` + id + `', 5)`,
		`INSERT INTO article_translations (article_id, locale, title, slug, excerpt, body) VALUES ('` + id + `', 'vi', 't', 'an-dam', 'e', '[]')`,
		`INSERT INTO tags (id, slug, names) VALUES ('` + id + `', 'an-dam', '{}')`,
		`INSERT INTO article_tags (article_id, tag_id) VALUES ('` + id + `', '` + id + `')`,
		`INSERT INTO article_slug_history (locale, old_slug, article_id) VALUES ('vi', 'cu', '` + id + `')`,
		`INSERT INTO admin_audit_log (id, actor_user_id, action, entity_type, entity_id) VALUES ('` + id + `', '` + id + `', 'article.create', 'article', 'x')`,
	} {
		if _, err := app.Exec(ctx, q); err != nil {
			t.Fatalf("the runtime role must be able to write: %s: %v", q, err)
		}
	}
	for _, tc := range []struct{ name, sql, code string }{
		{"publishing without a date", `UPDATE articles SET status = 'PUBLISHED'`, "23514"},
		{"a slug with an accent", `UPDATE article_translations SET slug = 'ăn-dặm'`, "23514"},
		{"a slug with a capital", `UPDATE article_translations SET slug = 'An-dam'`, "23514"},
		{"a body that is not an array", `UPDATE article_translations SET body = '{}'`, "23514"},
		{"a body over 64 KiB", `UPDATE article_translations SET body = jsonb_build_array(repeat('x', 70000))`, "23514"},
		{"the same slug in the locale twice", `WITH a AS (INSERT INTO articles (id, author_id, read_minutes) VALUES (gen_random_uuid(), '` + id + `', 1) RETURNING id)
			INSERT INTO article_translations SELECT id, 'vi', 't', 'an-dam', 'e', '[]' FROM a`, "23505"},
		{"deleting an article", `DELETE FROM articles`, "42501"},
		{"deleting a translation", `DELETE FROM article_translations`, "42501"},
		{"deleting an author", `DELETE FROM authors`, "42501"},
		{"deleting a tag", `DELETE FROM tags`, "42501"},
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
	for _, q := range []string{`DELETE FROM article_tags`, `DELETE FROM article_slug_history`} {
		if _, err := app.Exec(ctx, q); err != nil {
			t.Errorf("%s must be allowed: %v", q, err)
		}
	}
}
