package consume

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
)

// margin is slack on top of the longest life of an access token.
const margin = time.Minute

// UserDeleted runs del for a deleted account (docs/database-design.html §10), inside the consumer's
// transaction. It waits until no access
// token of the account can be accepted any more: cart checks the token's signature only, so a cart
// write by a token issued just before the deletion would otherwise bring the data back after it.
// Refresh tokens are gone with the account, so no newer token follows. The same holds for every
// service that checks the token's signature only.
func UserDeleted(del func(ctx context.Context, tx pgx.Tx, userID string) error, now func() time.Time) Handler {
	return func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error {
		var ev eventsv1.UserDeleted
		if err := proto.Unmarshal(msg.Data(), &ev); err != nil {
			return fmt.Errorf("user.deleted payload: %w", err)
		}
		if ev.GetOccurredAt() == nil || ev.GetUserId() == "" { // a missing time would read as 1970 and skip the wait
			return errors.New("user.deleted without occurred_at or user_id")
		}
		due := ev.GetOccurredAt().AsTime().Add(authn.MaxUserTokenAge + margin)
		if wait := due.Sub(now()); wait > 0 {
			return RetryAfter(wait)
		}
		return del(ctx, tx, ev.GetUserId())
	}
}
