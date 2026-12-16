package audit_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

// The table as docs/database-design.html §1.1 has it.
const ddl = `CREATE TABLE admin_audit_log (
  id uuid PRIMARY KEY, actor_user_id uuid NOT NULL, action text NOT NULL, entity_type text NOT NULL, entity_id text NOT NULL,
  before jsonb, after jsonb, request_id text, created_at timestamptz NOT NULL DEFAULT now())`

func conn(t *testing.T) *pgx.Conn {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if _, err := db.Exec(ctx, ddl); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestAppend(t *testing.T) {
	db := conn(t)
	ctx := logging.WithRequestID(context.Background(), "req-1")
	actor := uuid.New()
	if err := audit.Append(ctx, db, audit.Entry{Actor: actor, Action: "role.grant", EntityType: "user", EntityID: "u1", After: []byte(`{"role":"ADMIN"}`)}); err != nil {
		t.Fatal(err)
	}
	var got, action, req, after string
	var before *string
	if err := db.QueryRow(ctx, `SELECT actor_user_id::text, action, request_id, before::text, after::text FROM admin_audit_log`).Scan(&got, &action, &req, &before, &after); err != nil {
		t.Fatal(err)
	}
	if got != actor.String() || action != "role.grant" || req != "req-1" || before != nil || after != `{"role": "ADMIN"}` {
		t.Errorf("row = %s %s %s before=%v after=%s", got, action, req, before, after)
	}

	// No request id on ctx: NULL, not "".
	if err := audit.Append(context.Background(), db, audit.Entry{Action: "role.revoke", EntityType: "user", EntityID: "u1"}); err != nil {
		t.Fatal(err)
	}
	var nulls int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM admin_audit_log WHERE action = 'role.revoke' AND request_id IS NULL AND after IS NULL AND actor_user_id = $1`, uuid.Nil).Scan(&nulls); err != nil || nulls != 1 {
		t.Errorf("rows with NULL request id/after and the nil actor = %d, %v", nulls, err)
	}
}

func TestAppendRefusesAnIncompleteEntryAndRollsBackWithItsTransaction(t *testing.T) {
	db := conn(t)
	ctx := context.Background()
	if err := audit.Append(ctx, db, audit.Entry{EntityType: "user", EntityID: "u1"}); err == nil {
		t.Error("an entry without an action was appended")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := audit.Append(ctx, tx, audit.Entry{Action: "role.grant", EntityType: "user", EntityID: "u1"}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM admin_audit_log`).Scan(&n); err != nil || n != 0 {
		t.Errorf("rows = %d, %v; the row outlived its transaction", n, err)
	}
}
