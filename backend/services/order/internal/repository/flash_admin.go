package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository/sqlcdb"
)

// FlashSale returns the sale with its items, or model.ErrNotFound.
func (r *Order) FlashSale(ctx context.Context, id string) (model.FlashSale, error) {
	row, err := r.q.FindFlashSale(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.FlashSale{}, model.ErrNotFound
	}
	if err != nil {
		return model.FlashSale{}, wrap("find flash sale", err)
	}
	items, err := r.q.FindFlashSaleItems(ctx, id)
	if err != nil {
		return model.FlashSale{}, wrap("find flash sale items", err)
	}
	s := model.FlashSale{ID: row.ID, Name: row.Name, StartsAt: row.StartsAt, EndsAt: row.EndsAt, Ended: row.Ended}
	for _, it := range items {
		s.Items = append(s.Items, model.FlashItem{SkuID: it.SkuID, SalePrice: it.SalePrice, Quota: it.Quota, Sold: it.Sold, PerUserLimit: it.PerUserLimit})
	}
	return s, nil
}

// FlashSales lists the sales without their items, the latest start first.
func (r *Order) FlashSales(ctx context.Context) ([]model.FlashSale, error) {
	rows, err := r.q.FindFlashSales(ctx)
	out := make([]model.FlashSale, len(rows))
	for i, row := range rows {
		out[i] = model.FlashSale{ID: row.ID, Name: row.Name, StartsAt: row.StartsAt, EndsAt: row.EndsAt, Ended: row.Ended}
	}
	return out, wrap("find flash sales", err)
}

// CreateFlashSale inserts the sale and its items; false when the id exists already (the caller compares).
func (r *Order) CreateFlashSale(ctx context.Context, actor uuid.UUID, s model.FlashSale) (bool, error) {
	changed, err := r.write(ctx, audit.Entry{Actor: actor, Action: "flash_sale.create", EntityType: "flash_sale", EntityID: s.ID, After: jsonOf(map[string]any{"name": s.Name, "items": len(s.Items)})},
		func(q *sqlcdb.Queries) (int64, error) {
			n, err := q.InsertFlashSale(ctx, sqlcdb.InsertFlashSaleParams{ID: s.ID, Name: s.Name, StartsAt: s.StartsAt, EndsAt: s.EndsAt})
			if err != nil || n == 0 {
				return 0, err
			}
			p := sqlcdb.InsertFlashSaleItemsParams{FlashSaleID: s.ID}
			for _, it := range s.Items {
				p.SkuIds, p.SalePrices, p.Quotas, p.PerUserLimits = append(p.SkuIds, it.SkuID), append(p.SalePrices, it.SalePrice), append(p.Quotas, it.Quota), append(p.PerUserLimits, it.PerUserLimit)
			}
			return n, q.InsertFlashSaleItems(ctx, p)
		})
	return changed, wrap("create flash sale", err)
}

// EndFlashSale ends the sale now and tells catalog (outbox, same transaction); false when it had ended or is not there.
func (r *Order) EndFlashSale(ctx context.Context, actor uuid.UUID, id string) (bool, error) {
	changed, err := r.writeTx(ctx, audit.Entry{Actor: actor, Action: "flash_sale.end", EntityType: "flash_sale", EntityID: id},
		func(tx pgx.Tx, q *sqlcdb.Queries) (int64, error) {
			n, err := q.EndFlashSale(ctx, id)
			if err != nil || n == 0 {
				return 0, err
			}
			return n, flashEnded(ctx, tx, id, "")
		})
	return changed, wrap("end flash sale", err)
}

// DiscardFlashSale deletes a sale catalog refused, and tells catalog so that a create still in flight shows nothing.
func (r *Order) DiscardFlashSale(ctx context.Context, actor uuid.UUID, id, reason string) error {
	_, err := r.writeTx(ctx, audit.Entry{Actor: actor, Action: "flash_sale.discard", EntityType: "flash_sale", EntityID: id, After: jsonOf(map[string]any{"reason": reason})},
		func(tx pgx.Tx, q *sqlcdb.Queries) (int64, error) {
			if err := q.DeleteFlashSaleItems(ctx, id); err != nil {
				return 0, err
			}
			if err := q.DeleteFlashSale(ctx, id); err != nil {
				return 0, err
			}
			return 1, flashEnded(ctx, tx, id, "")
		})
	return wrap("discard flash sale", err)
}

// flashEnded tells catalog the sale ended, or with sku only that SKU (its quota is gone).
func flashEnded(ctx context.Context, tx pgx.Tx, id, sku string) error {
	ev := &eventsv1.FlashSaleEnded{EventId: newID(), OccurredAt: timestamppb.Now(), FlashSaleId: id, SkuId: sku}
	return outbox.Append(ctx, tx, "flash_sale", id, "order.flash_sale_ended", ev)
}
