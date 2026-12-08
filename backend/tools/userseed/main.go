// Command userseed loads synthetic users into user's dev database: accounts, children, addresses,
// consents and notification preferences, plus a small made-up administrative-division list.
// Nothing here is real personal data (see generate in gen.go). Deterministic: the same -seed and
// -count give the same rows with the same ids, so re-running changes nothing. A bigger -count with
// the same -seed only adds users (the first ones are identical). Do not change -seed on a database
// that already holds data: ids derive from the position, so another seed would add new children,
// addresses and consents under the existing users instead of new users.
//
// Dev only — it refuses any database that is not on this machine:
//
//	USER_SEED_DATABASE_URL=postgres://user_app:dev_only@127.0.0.1:5432/user?sslmode=disable \
//	  go run ./tools/userseed -count 1000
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
	count := flag.Int("count", 1000, "number of users to generate")
	seedFlag := flag.Uint64("seed", 1, "random seed: same seed and count, same data")
	flag.Parse()

	if err := run(*seedFlag, *count, os.Getenv("USER_SEED_DATABASE_URL")); err != nil {
		fmt.Fprintln(os.Stderr, "userseed:", err)
		os.Exit(1)
	}
}

func run(rngSeed uint64, count int, dsn string) error {
	if dsn == "" {
		return fmt.Errorf("set USER_SEED_DATABASE_URL (a postgres:// URL to the local dev database)")
	}
	if !devdb.IsLocalDSN(dsn) {
		return fmt.Errorf("refusing a database that is not on this machine: seed data never goes past dev")
	}
	ds, err := generate(rngSeed, count)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	if err := seed(ctx, conn, ds); err != nil {
		return err
	}
	fmt.Printf("seeded %d users, %d children, %d addresses, %d consents, %d notification preferences, %d divisions\n",
		len(ds.Users), len(ds.Children), len(ds.Addresses), len(ds.Consents), len(ds.Prefs), len(ds.Divisions))
	return nil
}
