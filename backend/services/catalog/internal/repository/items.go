package repository

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

const lockProductItems int64 = 2026121001

// itemsPage is how many products one transaction of the daily pass writes.
const itemsPage = 200

// publishItems appends catalog.product_changed with the whole current state of each product (docs/backend-plan.html §5.8). Call it in the
// transaction that made the change, after listing_price was refreshed.
func publishItems(ctx context.Context, q *sqlcdb.Queries, db outbox.Execer, pids []string) error {
	if len(pids) == 0 {
		return nil
	}
	rows, err := q.ListProductItems(ctx, pids)
	if err != nil {
		return fmt.Errorf("read product state: %w", err)
	}
	var skus []string
	for _, r := range rows {
		skus = append(skus, r.SkuIds...)
	}
	stocked := map[string]bool{}
	if len(skus) > 0 {
		av, err := q.GetAvailability(ctx, skus)
		if err != nil {
			return fmt.Errorf("read availability: %w", err)
		}
		for _, a := range av {
			stocked[a.SkuID] = a.Available > 0
		}
	}
	now := timestamppb.New(time.Now())
	for _, r := range rows {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		ev := &eventsv1.ProductChanged{EventId: id.String(), OccurredAt: now, ProductId: r.ID, Status: r.Status,
			NameVi: r.NameVi, SlugVi: r.SlugVi, NameEn: r.NameEn, SlugEn: r.SlugEn, CategoryId: r.CategoryID, BrandId: r.BrandID,
			AgeMinMonths: r.AgeMinMonths, AgeMaxMonths: r.AgeMaxMonths, ListPriceVnd: r.ListPrice, SalePriceVnd: r.SalePrice,
			InStock: slices.ContainsFunc(r.SkuIds, func(s string) bool { return stocked[s] })}
		if err := outbox.Append(ctx, db, "product", r.ID, "catalog.product_changed", ev); err != nil {
			return err
		}
	}
	return nil
}

// publish writes the state of the products, one transaction per call.
func (r *Listing) publish(ctx context.Context, pids []string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error { return publishItems(ctx, r.q.WithTx(tx), tx, pids) })
}

// PublishStockChanges implements service.ListingRepository: it writes the state of the products whose stock moved since `since`. Stock moves on
// the hot paths (Reserve, Commit), which must not pay for an event, so this finds what moved instead; a product that sells every minute
// is written every minute, and the compacted topic keeps only the last.
func (r *Listing) PublishStockChanges(ctx context.Context, since time.Time) (model.JobRun, error) {
	return r.locked(ctx, lockProductItems, func(q *sqlcdb.Queries) (model.JobRun, error) {
		ids, err := q.ListProductsWithStockActivity(ctx, since)
		if err != nil {
			return model.JobRun{}, fmt.Errorf("list products with stock activity: %w", err)
		}
		for chunk := range slices.Chunk(ids, itemsPage) {
			if err := r.publish(ctx, chunk); err != nil {
				return model.JobRun{}, err
			}
		}
		return model.JobRun{Rows: len(ids)}, nil
	})
}

// PublishAllItems implements service.ListingRepository: every product's state, in pages. It makes up for what the other paths cannot see
// (a lot expiring by its date, a missed event, a product that existed before the stream) and is what a new reader of the topic starts from.
func (r *Listing) PublishAllItems(ctx context.Context) (model.JobRun, error) {
	return r.locked(ctx, lockProductItems, func(q *sqlcdb.Queries) (model.JobRun, error) {
		n, after := 0, uuid.Nil.String()
		for {
			ids, err := q.ListProductIDsAfter(ctx, sqlcdb.ListProductIDsAfterParams{After: after, PageSize: itemsPage})
			if err != nil {
				return model.JobRun{}, fmt.Errorf("list products: %w", err)
			}
			if len(ids) == 0 {
				return model.JobRun{Rows: n}, nil
			}
			if err := r.publish(ctx, ids); err != nil {
				return model.JobRun{}, err
			}
			n, after = n+len(ids), ids[len(ids)-1]
		}
	})
}
