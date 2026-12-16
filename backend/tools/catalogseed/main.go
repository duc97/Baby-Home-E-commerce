// Command catalogseed loads the dev catalog (backend-steps.html B2.2) into catalog's database:
// seed/sources.json (committed — names vi/en, prices, flags) plus, when present, the crawler's
// descriptions and images from seed/crawled/. Idempotent: ids are derived from the product keys
// (p1..p12 are the frontend mock's ids), so re-running updates rows instead of adding new ones.
//
// Dev only — it refuses any database that is not on this machine:
//
//	CATALOG_SEED_DATABASE_URL=postgres://catalog_app:dev_only@127.0.0.1:5432/catalog?sslmode=disable \
//	  go run ./tools/catalogseed
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/tools/internal/devdb"
)

func main() {
	srcPath := flag.String("sources", "services/catalog/seed/sources.json", "our catalog data")
	crawledDir := flag.String("crawled", "services/catalog/seed/crawled", "crawler output (optional)")
	flag.Parse()

	if err := run(*srcPath, *crawledDir, os.Getenv("CATALOG_SEED_DATABASE_URL")); err != nil {
		fmt.Fprintln(os.Stderr, "catalogseed:", err)
		os.Exit(1)
	}
}

func run(srcPath, crawledDir, dsn string) error {
	if dsn == "" {
		return fmt.Errorf("set CATALOG_SEED_DATABASE_URL (a postgres:// URL to the local dev database)")
	}
	if !devdb.IsLocalDSN(dsn) {
		return fmt.Errorf("refusing a database that is not on this machine: seed data never goes past dev")
	}
	src, err := loadSources(srcPath)
	if err != nil {
		return err
	}
	extras, err := loadCrawled(crawledDir)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	if err := seed(ctx, conn, src, extras, time.Now()); err != nil {
		return err
	}
	fmt.Printf("seeded %d products (%d with crawled extras), %d categories, %d brands\n",
		len(src.Products), len(extras), len(src.Categories), len(src.Brands))
	return nil
}
