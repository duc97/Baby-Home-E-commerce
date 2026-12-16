// Package migrate applies a service's embedded goose migrations — run once before each deploy
// as a run-to-completion container, never at service startup (docs/backend-plan.html §4.3:
// with several replicas starting at once, every one of them would migrate). Config: <SVC>_ENV and
// <SVC>_MIGRATE_DATABASE_URL_FILE (the migrator credential, not the runtime one).
//
//	migrate [up]   apply every pending migration (default)
//	migrate down   roll back the last one — <SVC>_ENV=dev only: elsewhere rollback is a new
//	               forward migration (a Down can drop data or re-grant revoked privileges)
//	migrate status list applied and pending migrations
//
// A Postgres advisory lock (goose session locker) serialises concurrent runs: two migrate
// jobs started together apply each migration once, not twice.
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver "pgx"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

type migrateConfig struct {
	Env string `env:"ENV,required"`
	// The migrator credential (owns the schema) — not the runtime one. Vault issues it from
	// the <svc>-migrator role in production (infra/README.md).
	DatabaseURL config.SecretFile `env:"MIGRATE_DATABASE_URL_FILE,required"`
}

// Run executes args (default "up") against the service's database and returns the process exit code.
func Run(ctx context.Context, serviceName string, migrations fs.FS, args []string) int {
	cmd := "up"
	if len(args) > 0 {
		cmd = args[0]
	}
	cfg, err := config.Load[migrateConfig](serviceName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	logger, err := logging.New(os.Stdout, logging.Config{Service: serviceName, Env: cfg.Env})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	log := logging.Component(logger, "migrate")
	if err := apply(ctx, log, serviceName, migrations, cfg, cmd); err != nil {
		log.ErrorContext(ctx, "migration failed", "command", cmd, "error", err)
		return 1
	}
	return 0
}

func apply(ctx context.Context, log *slog.Logger, serviceName string, migrations fs.FS, cfg migrateConfig, cmd string) error {
	if cmd == "down" && cfg.Env != "dev" {
		return fmt.Errorf("down is refused with %s_ENV=%s: roll back with a new forward migration", strings.ToUpper(serviceName), cfg.Env)
	}
	url, err := cfg.DatabaseURL.Read()
	if err != nil {
		return err
	}
	db, err := sql.Open("pgx", url.Reveal())
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = db.Close() }()
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("migration lock: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}

	switch cmd {
	case "up":
		results, err := p.Up(ctx)
		for _, r := range results {
			log.InfoContext(ctx, "migration applied", "migration", r.Source.Path, "duration_ms", r.Duration.Milliseconds())
		}
		if err == nil && len(results) == 0 {
			log.InfoContext(ctx, "no pending migrations")
		}
		return err
	case "down":
		r, err := p.Down(ctx)
		if r != nil {
			log.InfoContext(ctx, "migration rolled back", "migration", r.Source.Path)
		}
		return err
	case "status":
		statuses, err := p.Status(ctx)
		for _, s := range statuses {
			log.InfoContext(ctx, "migration status", "migration", s.Source.Path, "state", string(s.State))
		}
		return err
	default:
		return fmt.Errorf("unknown command %q (up, down, status)", cmd)
	}
}
