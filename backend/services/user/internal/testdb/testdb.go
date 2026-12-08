// Package testdb starts a throwaway Postgres the way the dev stack has it, with user's schema
// from its migrations and the connection as user_app, the runtime role. For tests only.
package testdb

import (
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/migrations"
)

// Start returns user_app's database URL as a credential file. initScript is the path of
// infra/postgres/init/02-service-databases.sh from the calling test's directory.
func Start(t testing.TB, initScript string) config.SecretFile {
	t.Helper()
	return pgtest.Start(t, initScript, "user", migrations.FS)
}
