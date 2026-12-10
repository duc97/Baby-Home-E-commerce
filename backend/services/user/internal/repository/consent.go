package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository/sqlcdb"
)

// consentSource is where the answer was given. Every client is the web storefront until the apps
// exist; the client never chooses it.
const consentSource = "WEB"

// appendConsent writes a consent row and its consent.changed outbox event in the transaction
// that q and db belong to, which must already hold the user's row lock: the row's UUIDv7 and
// clock_timestamp() are taken after it, so the order of the rows is the order of the commits.
func appendConsent(ctx context.Context, q *sqlcdb.Queries, db outbox.Execer, userID, purpose string, granted bool, version string) (time.Time, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return time.Time{}, err
	}
	at, err := q.InsertConsent(ctx, sqlcdb.InsertConsentParams{ID: id.String(), UserID: userID, Purpose: purpose, Granted: granted, PolicyVersion: version, Source: consentSource})
	if err != nil {
		return time.Time{}, fmt.Errorf("insert consent: %w", err)
	}
	eventID, err := uuid.NewV7()
	if err != nil {
		return time.Time{}, err
	}
	msg := &eventsv1.ConsentChanged{EventId: eventID.String(), OccurredAt: timestamppb.New(at), UserId: userID,
		Purpose: eventsv1.ConsentPurpose(eventsv1.ConsentPurpose_value["CONSENT_PURPOSE_"+purpose]), Granted: granted, PolicyVersion: version}
	return at, outbox.Append(ctx, db, "user", userID, "consent.changed", msg)
}

// republishBatch is how many events one transaction writes.
const republishBatch = 500

// RepublishConsents writes a consent.changed event for the answer in force to every shareable purpose of every ACTIVE account,
// with the time the answer was given, and returns how many. tracking needs them to know who agreed before it existed (B8.6); the
// users it cannot place in time order are safe, because it never lets an older answer replace a newer one, so running it again
// or alongside live changes only repeats events. Not under a user's lock for the same reason.
func (r *Profile) RepublishConsents(ctx context.Context) (int, error) {
	rows, err := r.q.ListShareableConsents(ctx)
	if err != nil {
		return 0, fmt.Errorf("list consents: %w", err)
	}
	for start := 0; start < len(rows); start += republishBatch {
		batch := rows[start:min(start+republishBatch, len(rows))]
		err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
			for _, c := range batch {
				id, err := uuid.NewV7()
				if err != nil {
					return err
				}
				msg := &eventsv1.ConsentChanged{EventId: id.String(), OccurredAt: timestamppb.New(c.CreatedAt), UserId: c.UserID,
					Purpose: eventsv1.ConsentPurpose(eventsv1.ConsentPurpose_value["CONSENT_PURPOSE_"+c.Purpose]), Granted: c.Granted, PolicyVersion: c.PolicyVersion}
				if err := outbox.Append(ctx, tx, "user", c.UserID, "consent.changed", msg); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return start, err
		}
	}
	return len(rows), nil
}

// childDataGranted is model.ErrConsentRequired unless the newest CHILD_DATA row (any version) is a
// grant; none is not granted. Call it after the user's lock, so a withdrawal and an AddChild cannot both slip through.
func childDataGranted(ctx context.Context, q *sqlcdb.Queries, userID string) error {
	c, err := q.LatestConsent(ctx, sqlcdb.LatestConsentParams{UserID: userID, Purpose: model.ConsentChildData})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !c.Granted {
		return model.ErrConsentRequired
	}
	if err != nil {
		return fmt.Errorf("read consent: %w", err)
	}
	return nil
}

// SetConsent records the answer for purpose unless it is already the one in force (same grant, same
// version: no row, no event). Withdrawing CHILD_DATA deletes the user's children in the same transaction.
func (r *Profile) SetConsent(ctx context.Context, userID, purpose string, granted bool, version string) (out model.SetConsentResult, err error) {
	err = r.txWith(ctx, userID, func(q *sqlcdb.Queries, db outbox.Execer) error {
		changed := false
		cur, err := q.LatestConsent(ctx, sqlcdb.LatestConsentParams{UserID: userID, Purpose: purpose})
		switch {
		case err == nil && cur.Granted == granted && cur.PolicyVersion == version:
			out.Consent = model.Consent{Purpose: purpose, Granted: granted, PolicyVersion: version, UpdatedAt: cur.CreatedAt}
		case err == nil || errors.Is(err, pgx.ErrNoRows):
			at, err := appendConsent(ctx, q, db, userID, purpose, granted, version)
			if err != nil {
				return err
			}
			out.Consent = model.Consent{Purpose: purpose, Granted: granted, PolicyVersion: version, UpdatedAt: at}
			changed = true
		default:
			return fmt.Errorf("read consent: %w", err)
		}
		if purpose == model.ConsentChildData && !granted {
			n, err := q.DeleteChildren(ctx, userID)
			if err != nil {
				return fmt.Errorf("delete children: %w", err)
			}
			out.ChildrenDeleted = int(n)
		}
		if changed && (purpose == model.ConsentChildData || purpose == model.ConsentPersonalization) {
			return r.profileChanged(ctx, q, db, userID, time.Now())
		}
		return nil
	})
	return out, err
}

func (r *Profile) consents(ctx context.Context, userID string) ([]model.Consent, error) {
	rows, err := r.q.ListCurrentConsents(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list consents: %w", err)
	}
	out := make([]model.Consent, len(rows))
	for i, x := range rows {
		out[i] = model.Consent{Purpose: x.Purpose, Granted: x.Granted, PolicyVersion: x.PolicyVersion, UpdatedAt: x.CreatedAt}
	}
	return out, nil
}
