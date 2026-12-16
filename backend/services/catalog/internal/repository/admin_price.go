package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

// lockSku locks the SKU of the product; model.ErrNotFound when it is not there or is another product's.
func lockSku(ctx context.Context, q *sqlcdb.Queries, pid, skuID string) (sqlcdb.GetSkuForUpdateRow, error) {
	row, err := q.GetSkuForUpdate(ctx, sqlcdb.GetSkuForUpdateParams{ID: skuID, ProductID: pid})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, model.ErrNotFound
	}
	return row, err
}

// errNeedsApproval rolls a price change back so that SetSkuPrice files it as a request instead.
var errNeedsApproval = errors.New("needs a second admin")

// SetSkuPrice implements service.AdminRepository. A regular-price change leaves a history row and a
// catalog.price_changed outbox row in the same transaction; a compare-at-only change leaves neither. A drop of more than
// half below the highest price of the last 7 days is only filed (AdminProduct.PendingID): another ADMIN applies it with ApprovePrice (P3b).
func (r *Admin) SetSkuPrice(ctx context.Context, actor uuid.UUID, pid, skuID string, version int32, p model.PriceChange) (model.AdminProduct, error) {
	prod, err := r.write(ctx, actor, pid, false, false, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		return setPrice(ctx, tx, q, actor, pid, skuID, version, p)
	})
	if !errors.Is(err, errNeedsApproval) {
		return prod, err
	}
	id := newID()
	if err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := r.q.WithTx(tx).InsertPendingPrice(ctx, sqlcdb.InsertPendingPriceParams{ID: id, ProductID: pid, SkuID: skuID, Version: version, Price: p.Price, CompareAt: p.CompareAt, RequestedBy: actor.String()}); err != nil {
			return err
		}
		return record(ctx, tx, actor, "price.request", "pending_price_change", id, nil, map[string]any{"sku_id": skuID, "price": p.Price, "compare_at_price": p.CompareAt})
	}); err != nil {
		return model.AdminProduct{}, writeError(err)
	}
	if prod, err = r.GetAdminProduct(ctx, pid); err == nil {
		prod.PendingID = id
	}
	return prod, err
}

func setPrice(ctx context.Context, tx pgx.Tx, q *sqlcdb.Queries, actor uuid.UUID, pid, skuID string, version int32, p model.PriceChange) error {
	if _, err := bump(ctx, q, pid, version); err != nil {
		return err
	}
	old, err := lockSku(ctx, q, pid, skuID)
	if err != nil {
		return err
	}
	before, after := map[string]any{}, map[string]any{"product_id": pid}
	diff(before, after, "price", old.Price, &p.Price)
	diff(before, after, "compare_at_price", deref(old.CompareAtPrice), &p.CompareAt)
	if len(before) == 0 {
		return errNoChange
	}
	if p.Price != old.Price {
		if n, err := q.CountSchedulesAtOrAbove(ctx, sqlcdb.CountSchedulesAtOrAboveParams{SkuID: skuID, At: time.Now(), Price: p.Price}); err != nil {
			return err
		} else if n > 0 { // a campaign must stay below the regular price
			return model.ErrScheduleAbovePrice
		}
		high, err := q.RecentHighPrice(ctx, skuID)
		if err != nil {
			return err
		}
		if p.Price*2 < max(old.Price, high) && !p.Approved { // more than half below the week's high needs a second ADMIN
			return errNeedsApproval
		}
		if !p.Confirm && p.Price*100 > old.Price*(100+p.MaxRisePct) { // a big rise: probably a typo
			return model.ErrLargePriceChange
		}
		if err := q.InsertPriceHistory(ctx, sqlcdb.InsertPriceHistoryParams{ID: newID(), SkuID: skuID, OldPrice: old.Price, NewPrice: p.Price, ChangedBy: actor.String()}); err != nil {
			return err
		}
		ev := &eventsv1.PriceChanged{EventId: newID(), OccurredAt: timestamppb.Now(), SkuId: skuID, ProductId: pid, OldPriceVnd: old.Price, NewPriceVnd: p.Price}
		if err := outbox.Append(ctx, tx, "sku", skuID, "catalog.price_changed", ev); err != nil {
			return err
		}
	}
	if err := q.SetSkuPrice(ctx, sqlcdb.SetSkuPriceParams{ID: skuID, Price: p.Price, CompareAtPrice: p.CompareAt}); err != nil {
		return err
	}
	if err := refreshListing(ctx, q, pid); err != nil {
		return err
	}
	return record(ctx, tx, actor, "sku.price", "sku", skuID, before, after)
}

// CreatePriceSchedule implements service.AdminRepository; the EXCLUDE constraint refuses an overlap.
func (r *Admin) CreatePriceSchedule(ctx context.Context, actor uuid.UUID, pid, skuID string, version int32, c model.Campaign) (model.AdminProduct, error) {
	return r.write(ctx, actor, pid, false, false, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		prod, err := bump(ctx, q, pid, version)
		if err != nil {
			return err
		}
		sku, err := lockSku(ctx, q, pid, skuID)
		if err != nil {
			return err
		}
		if prod.PromotionRestricted {
			return model.ErrPromotionRestricted
		}
		if c.Price >= sku.Price {
			return bad("a campaign price is below the regular price")
		}
		if c.Price*2 < sku.Price { // a deeper cut goes through the regular price, which needs a second ADMIN
			return bad("a campaign price is at most half off the regular price")
		}
		if now := time.Now(); c.Start.Before(now) { // a start a little in the past means now, so it cannot overlap a schedule just ended
			c.Start = now
		}
		if !c.End.After(c.Start) {
			return bad("the period is already over")
		}
		id := newID()
		if err := q.InsertCampaign(ctx, sqlcdb.InsertCampaignParams{ID: id, SkuID: skuID, Price: c.Price, StartsAt: c.Start, EndsAt: c.End}); err != nil {
			return err
		}
		if err := refreshListing(ctx, q, pid); err != nil {
			return err
		}
		return record(ctx, tx, actor, "price_schedule.create", "price_schedule", id, nil,
			map[string]any{"sku_id": skuID, "price": c.Price, "starts_at": c.Start, "ends_at": c.End})
	})
}

// EndPriceSchedule implements service.AdminRepository: a schedule not started is deleted, a running one ends now.
func (r *Admin) EndPriceSchedule(ctx context.Context, actor uuid.UUID, pid, skuID, scheduleID string, version int32) (model.AdminProduct, error) {
	return r.write(ctx, actor, pid, false, false, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		if _, err := bump(ctx, q, pid, version); err != nil {
			return err
		}
		if _, err := lockSku(ctx, q, pid, skuID); err != nil {
			return err
		}
		s, err := q.GetScheduleForUpdate(ctx, sqlcdb.GetScheduleForUpdateParams{ID: scheduleID, SkuID: skuID})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNotFound
		}
		if err != nil {
			return err
		}
		now := time.Now()
		if s.Source != "CAMPAIGN" || !s.EndsAt.After(now) {
			return bad("only a CAMPAIGN schedule that has not ended can be ended here")
		}
		outcome := "ended"
		if !s.StartsAt.Before(now) {
			outcome = "deleted"
			err = q.DeleteSchedule(ctx, scheduleID)
		} else {
			err = q.EndSchedule(ctx, sqlcdb.EndScheduleParams{ID: scheduleID, At: now})
		}
		if err != nil {
			return err
		}
		if err := refreshListing(ctx, q, pid); err != nil {
			return err
		}
		return record(ctx, tx, actor, "price_schedule.end", "price_schedule", scheduleID,
			map[string]any{"sku_id": skuID, "price": s.Price, "starts_at": s.StartsAt, "ends_at": s.EndsAt}, map[string]any{"outcome": outcome})
	})
}

// CreateBundle implements service.AdminRepository. The component SKUs are share-locked, so one cannot be
// deactivated between the check that it sells and the commit.
func (r *Admin) CreateBundle(ctx context.Context, actor uuid.UUID, pid string, version int32, b model.NewBundle) (model.AdminProduct, error) {
	return r.write(ctx, actor, pid, false, false, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		ids, qtys := make([]string, len(b.Components)), make([]int32, len(b.Components))
		for i, c := range b.Components {
			ids[i], qtys[i] = c.SkuID, c.Qty
		}
		// Lock order: products (the combo's and its components', one statement, ascending), then SKUs, like every other admin
		// write (bump, then the SKU). Bumping the combo's product first and the components' products after would cross
		// ScheduleFlashSale, which takes every product it touches in ascending order.
		components, err := q.ProductsOfSkus(ctx, ids)
		if err != nil {
			return err
		}
		if _, err := q.LockProducts(ctx, append(components, pid)); err != nil {
			return err
		}
		if _, err := bump(ctx, q, pid, version); err != nil {
			return err
		}
		if n, err := q.CountOptions(ctx, pid); err != nil {
			return err
		} else if n > 0 {
			return bad("a combo goes on a product without variant axes")
		}
		rows, err := q.LockComponents(ctx, ids)
		if err != nil {
			return err
		}
		if len(rows) != len(ids) {
			return bad("a component SKU does not exist")
		}
		for _, c := range rows {
			if c.IsBundle || !c.Sellable {
				return bad("components must be SKUs on sale that are not combos")
			}
		}
		order, err := q.NextSkuOrder(ctx, pid)
		if err != nil {
			return err
		}
		id := newID()
		if err := q.InsertBundleSku(ctx, sqlcdb.InsertBundleSkuParams{ID: id, ProductID: pid, SkuCode: b.Code, Price: b.Price, CompareAtPrice: b.CompareAt, WeightGrams: b.WeightGrams, SortOrder: order}); err != nil {
			return err
		}
		if err := q.InsertBundleComponents(ctx, sqlcdb.InsertBundleComponentsParams{BundleSkuID: id, ComponentIds: ids, Qtys: qtys}); err != nil {
			return err
		}
		if gaps, err := q.CountBundleRestrictionGaps(ctx, pid); err != nil {
			return err
		} else if gaps > 0 {
			return model.ErrBundleRestricted
		}
		if err := refreshListing(ctx, q, pid); err != nil {
			return err
		}
		return record(ctx, tx, actor, "bundle.create", "sku", id, nil,
			map[string]any{"product_id": pid, "sku_code": b.Code, "price": b.Price, "components": b.Components})
	})
}
