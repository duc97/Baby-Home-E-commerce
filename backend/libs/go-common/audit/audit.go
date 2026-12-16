// Package audit writes admin_audit_log rows (docs/database-design.html §1.1): who changed what, with
// the row before and after. Append runs in the caller's transaction, so the change and its record
// commit or roll back together. The runtime role cannot UPDATE or DELETE the table.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

// Execer is what Append needs of a transaction: pgx.Tx and the sqlc DBTX both have it.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Entry is one admin action. Before and After hold ids and enums only, never personal data: the
// log outlives the account of the person it is about.
type Entry struct {
	Actor                uuid.UUID // uuid.Nil: an operator's command line, no account behind it
	Action               string    // "role.grant"
	EntityType, EntityID string
	Before, After        json.RawMessage // nil is SQL NULL (a create has no before, a delete no after)
}

// Append inserts the row, with the request id of ctx when it has one.
func Append(ctx context.Context, db Execer, e Entry) error {
	if e.Action == "" || e.EntityType == "" || e.EntityID == "" {
		return errors.New("audit entry needs an action, an entity type and an entity id")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	var reqID *string
	if r := logging.RequestID(ctx); r != "" {
		reqID = &r
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO admin_audit_log (id, actor_user_id, action, entity_type, entity_id, before, after, request_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, e.Actor, e.Action, e.EntityType, e.EntityID, e.Before, e.After, reqID); err != nil {
		return fmt.Errorf("append %s to admin_audit_log: %w", e.Action, err)
	}
	return nil
}
