// Command migrate applies catalog's embedded goose migrations: run once before each deploy as a
// run-to-completion container (see go-common/migrate).
package main

import (
	"context"
	"os"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/migrate"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/migrations"
)

func main() { os.Exit(run(context.Background(), os.Args[1:])) }

func run(ctx context.Context, args []string) int {
	return migrate.Run(ctx, "catalog", migrations.FS, args)
}
