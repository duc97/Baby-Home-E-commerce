// Package pgtest starts a throwaway Postgres the way the dev stack has it: roles and default
// privileges from infra's init script, the service's schema from its goose migrations run as
// <svc>_migrator, and the connection as <svc>_app, the runtime role. For tests only.
package pgtest

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver "pgx" for goose
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

// Start returns svc's runtime database URL as a credential file. initScript is the path of
// infra/postgres/init/02-service-databases.sh from the calling test's directory.
func Start(t testing.TB, initScript, svc string, migrations fs.FS) config.SecretFile {
	t.Helper()
	if t, ok := t.(*testing.T); ok {
		testcontainers.SkipIfProviderIsNotHealthy(t)
	}
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.WithInitScripts(initScript), testcontainers.WithEnv(map[string]string{"DEV_DB_PASSWORD": "dev_only"}), tcpostgres.BasicWaitStrategies())
	if c != nil {
		t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	}
	if err != nil {
		t.Fatal(err)
	}
	host, err := c.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := c.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatal(err)
	}
	dsn := func(role string) string {
		return fmt.Sprintf("postgres://%s:dev_only@%s:%s/%s?sslmode=disable", role, host, port.Port(), svc)
	}

	db, err := sql.Open("pgx", dsn(svc+"_migrator"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "database_url")
	if err := os.WriteFile(path, []byte(dsn(svc+"_app")), 0o600); err != nil {
		t.Fatal(err)
	}
	var f config.SecretFile
	if err := f.UnmarshalText([]byte(path)); err != nil {
		t.Fatal(err)
	}
	return f
}
