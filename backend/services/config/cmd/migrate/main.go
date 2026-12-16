// Command migrate applies config's embedded goose migrations: run once before each deploy as a
// run-to-completion container (see go-common/migrate).
package main

import (
	"context"
	"os"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/migrate"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/migrations"
)

func main() { os.Exit(migrate.Run(context.Background(), "config", migrations.FS, os.Args[1:])) }
