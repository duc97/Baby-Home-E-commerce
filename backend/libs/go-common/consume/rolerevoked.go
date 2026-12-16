package consume

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
)

// RoleRevoked runs void for an account that lost the ADMIN role (docs/admin-security-plan.html P3b), inside the consumer's
// transaction: its waiting requests are void, a second ADMIN must not approve what a taken-over account asked for. A request
// may still be written for a moment after the revoke (a call that passed the live check just before), so void runs one
// margin after the event and takes every request filed up to then. Other roles are skipped.
func RoleRevoked(void func(ctx context.Context, tx pgx.Tx, userID string, upTo time.Time) error, now func() time.Time) Handler {
	return func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error {
		var ev eventsv1.RoleRevoked
		if err := proto.Unmarshal(msg.Data(), &ev); err != nil {
			return fmt.Errorf("user.role_revoked payload: %w", err)
		}
		if ev.GetOccurredAt() == nil || ev.GetUserId() == "" {
			return errors.New("user.role_revoked without occurred_at or user_id")
		}
		if ev.GetRole() != "ADMIN" {
			return nil
		}
		upTo := ev.GetOccurredAt().AsTime().Add(margin)
		if wait := upTo.Sub(now()); wait > 0 {
			return RetryAfter(wait)
		}
		return void(ctx, tx, ev.GetUserId(), upTo)
	}
}
