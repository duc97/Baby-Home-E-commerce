package migrate_test

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/migrate"
	cart "github.com/duc97/Baby-Home-E-commerce/backend/services/cart/migrations"
	catalog "github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/migrations"
	content "github.com/duc97/Baby-Home-E-commerce/backend/services/content/migrations"
	notification "github.com/duc97/Baby-Home-E-commerce/backend/services/notification/migrations"
	order "github.com/duc97/Baby-Home-E-commerce/backend/services/order/migrations"
	payment "github.com/duc97/Baby-Home-E-commerce/backend/services/payment/migrations"
	user "github.com/duc97/Baby-Home-E-commerce/backend/services/user/migrations"
)

// Every service's migrations run as that service's migrator role, twice at once, then again
// (nothing pending), and leave its objects owned by the migrator — the production path.
func TestEveryServiceMigratesAsItsMigrator(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, "postgres:17",
		tcpostgres.WithInitScripts("../../../../infra/postgres/init/02-service-databases.sh"), testcontainers.WithEnv(map[string]string{"DEV_DB_PASSWORD": "dev_only"}), tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	host, _ := c.Host(ctx)
	port, _ := c.MappedPort(ctx, "5432/tcp")

	for name, fsys := range map[string]fs.FS{
		"catalog": catalog.FS, "user": user.FS, "cart": cart.FS, "order": order.FS,
		"payment": payment.FS, "content": content.FS, "notification": notification.FS,
	} {
		t.Run(name, func(t *testing.T) {
			dsn := fmt.Sprintf("postgres://%s_migrator:dev_only@%s:%s/%s?sslmode=disable", name, host, port.Port(), name)
			path := filepath.Join(t.TempDir(), "url")
			if err := os.WriteFile(path, []byte(dsn), 0o600); err != nil {
				t.Fatal(err)
			}
			prefix := strings.ToUpper(name)
			t.Setenv(prefix+"_ENV", "dev")
			t.Setenv(prefix+"_MIGRATE_DATABASE_URL_FILE", path)

			var wg sync.WaitGroup
			for range 2 { // two jobs started together: the advisory lock makes each migration run once
				wg.Add(1)
				go func() {
					defer wg.Done()
					if code := migrate.Run(ctx, name, fsys, []string{"up"}); code != 0 {
						t.Errorf("up exited %d", code)
					}
				}()
			}
			wg.Wait()
			for _, cmd := range []string{"up", "status"} {
				if code := migrate.Run(ctx, name, fsys, []string{cmd}); code != 0 {
					t.Fatalf("%s exited %d", cmd, code)
				}
			}
			if code := migrate.Run(ctx, name, fsys, []string{"sideways"}); code != 1 {
				t.Errorf("unknown command exited %d, want 1", code)
			}
			// down outside dev is refused before touching the database: rolling back an append-only
			// migration would silently give the app role UPDATE/DELETE again.
			t.Setenv(prefix+"_ENV", "prod")
			if code := migrate.Run(ctx, name, fsys, []string{"down"}); code != 1 {
				t.Errorf("down with ENV=prod exited %d, want 1", code)
			}

			conn, err := pgx.Connect(ctx, dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close(ctx) }()
			var applied, foreign int
			if err := conn.QueryRow(ctx, `SELECT count(*) FILTER (WHERE is_applied AND version_id > 0),
				(SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tableowner <> $1)
				FROM goose_db_version`, name+"_migrator").Scan(&applied, &foreign); err != nil {
				t.Fatal(err)
			}
			if applied == 0 || foreign != 0 {
				t.Errorf("applied = %d, tables not owned by the migrator = %d", applied, foreign)
			}
			var plain int // tables that churn all day carry their own autovacuum settings
			if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_class WHERE relkind = 'r' AND reloptions IS NULL AND relname IN
				('outbox', 'processed_events', 'stock_reservations', 'idempotency_keys', 'refresh_tokens', 'notifications')`).Scan(&plain); err != nil || plain != 0 {
				t.Errorf("churn tables without autovacuum settings = %d, %v", plain, err)
			}
		})
	}
}
