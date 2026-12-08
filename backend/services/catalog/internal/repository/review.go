package repository

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

// Reviews stores the shoppers' reviews.
type Reviews struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewReviews uses the pool.
func NewReviews(pool *pgxpool.Pool) *Reviews { return &Reviews{pool: pool, q: sqlcdb.New(pool)} }

// Insert writes the review as PENDING; false when the user already reviewed the product from the order.
func (r *Reviews) Insert(ctx context.Context, id, userID string, rev model.Review) (bool, error) {
	n, err := r.q.InsertReview(ctx, sqlcdb.InsertReviewParams{ID: id, ProductID: rev.ProductID, UserID: userID, OrderID: rev.OrderID,
		DisplayName: rev.DisplayName, Rating: int16(rev.Rating), Body: rev.Body}) // #nosec G115 -- the service checked 1-5
	if err != nil {
		return false, fmt.Errorf("insert review: %w", err)
	}
	return n == 1, nil
}

// DeleteUserData is what an account's deletion does here, inside the consumer's transaction: the reviews stay without the person.
func (r *Reviews) DeleteUserData(ctx context.Context, tx pgx.Tx, userID string) error {
	if err := r.q.WithTx(tx).ForgetReviewer(ctx, userID); err != nil {
		return fmt.Errorf("forget reviewer: %w", err)
	}
	return nil
}

// Ratings returns the totals of the products that have a stats row.
func (r *Reviews) Ratings(ctx context.Context, ids []string) ([]model.ProductRating, error) {
	rows, err := r.q.ProductRatings(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("product ratings: %w", err)
	}
	out := make([]model.ProductRating, len(rows))
	for i, s := range rows {
		out[i] = model.ProductRating{ProductID: s.ProductID, Sum: int64(s.RatingSum), Count: int64(s.RatingCount)}
	}
	return out, nil
}

// Published returns a page of size of the product's published reviews, newest first; next is the token of the page after it ("" at the end).
func (r *Reviews) Published(ctx context.Context, productID string, size int32, token string) (out []model.PublishedReview, next string, err error) {
	p := sqlcdb.PublishedReviewsParams{ProductID: productID, MaxRows: size + 1}
	if p.AfterAt, p.AfterID, err = cursorOf(token); err != nil {
		return nil, "", err
	}
	rows, err := r.q.PublishedReviews(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("published reviews: %w", err)
	}
	if len(rows) > int(size) {
		next, rows = tokenOf(*rows[size-1].PublishedAt, rows[size-1].ID), rows[:size]
	}
	for _, v := range rows { // SetStatus always sets published_at with PUBLISHED, so the pointer is never nil
		out = append(out, model.PublishedReview{ID: v.ID, DisplayName: v.DisplayName, Body: v.Body, Rating: int32(v.Rating), PublishedAt: *v.PublishedAt})
	}
	return out, next, nil
}

// Pending returns a page of size of the reviews waiting for a decision, oldest first; next is the token of the page after it ("" at the end).
func (r *Reviews) Pending(ctx context.Context, size int32, token string) (out []model.PendingReview, next string, err error) {
	p := sqlcdb.PendingReviewsParams{MaxRows: size + 1}
	if p.AfterAt, p.AfterID, err = cursorOf(token); err != nil {
		return nil, "", err
	}
	rows, err := r.q.PendingReviews(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("pending reviews: %w", err)
	}
	if len(rows) > int(size) {
		next, rows = tokenOf(rows[size-1].CreatedAt, rows[size-1].ID), rows[:size]
	}
	for _, v := range rows {
		out = append(out, model.PendingReview{ID: v.ID, ProductID: v.ProductID, OrderID: v.OrderID, DisplayName: v.DisplayName, Body: v.Body, Rating: int32(v.Rating), CreatedAt: v.CreatedAt})
	}
	return out, next, nil
}

// reviewActions is the audit action of a moderator's decision.
var reviewActions = map[string]string{"PUBLISHED": "review.publish", "REJECTED": "review.reject"}

// SetStatus gives the review the status, audited with the staff account, and says whether that changed anything. The row is
// locked, so two moderators at once leave one change and one audit row. model.ErrNotFound for an unknown id.
func (r *Reviews) SetStatus(ctx context.Context, actor uuid.UUID, id, status string) (changed bool, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		old, err := q.LockReview(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("lock review: %w", err)
		} else if old == status {
			return nil
		}
		if err := q.SetReviewStatus(ctx, sqlcdb.SetReviewStatusParams{ID: id, Status: status}); err != nil {
			return err
		}
		changed = true
		return record(ctx, tx, actor, reviewActions[status], "review", id, map[string]any{"status": old}, map[string]any{"status": status})
	})
	return changed, err
}

// cursorOf reads a page token: base64url of "RFC3339Nano time,uuid", the sort key of the last row of the page before.
func cursorOf(token string) (*time.Time, *string, error) {
	if token == "" {
		return nil, nil, nil
	}
	raw, derr := base64.RawURLEncoding.DecodeString(token)
	at, id, ok := strings.Cut(string(raw), ",")
	t, terr := time.Parse(time.RFC3339Nano, at)
	if derr != nil || !ok || terr != nil || uuid.Validate(id) != nil {
		return nil, nil, fmt.Errorf("%w: page token", model.ErrInvalidArgument)
	}
	return &t, &id, nil
}

// tokenOf is the page token of the page after the row (at, id).
func tokenOf(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "," + id))
}
