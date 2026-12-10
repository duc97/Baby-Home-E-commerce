package testdb

import (
	"context"
	"strings"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
)

// Querier is what the scan needs of a connection or a pool.
type Querier = pgtest.Querier

// Allowed is where the id of a deleted user may still be found in the user database, each with
// its reason (docs/database-design.html §10). "table.*" allows every column of a table. Any other
// hit is a leftover. Services B5-B8 keep their own list next to a scan of their own database; the
// catalog database's actor columns (sku_price_history.changed_by, inventory_movements.created_by)
// are allowed there for the same reason as admin_audit_log here: who changed a price is history.
var Allowed = map[string]string{
	"users.id":              "the row is kept, scrubbed (never hard-deleted: user_consents and granted_by point at it)",
	"user_consents.user_id": "consent history is the legal evidence of what the person agreed to; append-only",
	"outbox.aggregate_id":   "the user.deleted event (and the consent.changed, user.logged_in and user.profile_changed ones before it) name the id until the relay sends them and the cleanup removes them (B6.2)",
	"outbox.payload":        "protobuf with the user id as a string, same reason as aggregate_id",
	"admin_audit_log.*":     "append-only history of what staff did; an actor's id stays",
	"user_roles.granted_by": "rows the deleted user granted to others: the id is a pseudonym and the grant is history",
}

// Leftovers is pgtest.Leftovers: every table.column of the public schema that holds needle.
var Leftovers = pgtest.Leftovers

// Reidentifiable is Leftovers without the Allowed columns: empty means the deletion left nothing
// that names the person.
func Reidentifiable(ctx context.Context, db Querier, needle string) ([]string, error) {
	hits, err := Leftovers(ctx, db, needle)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, h := range hits {
		table, _, _ := strings.Cut(h, ".")
		if _, ok := Allowed[h]; !ok {
			if _, ok := Allowed[table+".*"]; !ok {
				out = append(out, h)
			}
		}
	}
	return out, nil
}
