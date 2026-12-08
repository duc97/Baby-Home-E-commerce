package repository

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

const reasonReceipt, reasonAdjustment = "PURCHASE_RECEIPT", "ADJUSTMENT"

// stockTx runs a stock write in one transaction as the staff account (the audit row is the transaction's).
// ref is the receipt or count id: calls with one id run one at a time. A deadlock or serialization failure is
// model.ErrRetryable; going under what is reserved is ErrBelowReserved; a quantity beyond int32 is invalid.
func (r *Admin) stockTx(ctx context.Context, actor uuid.UUID, ref string, fn func(tx pgx.Tx, q *sqlcdb.Queries, wh string) error) error {
	if actor == uuid.Nil {
		return model.ErrUnauthenticated
	}
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.LockStockRef(ctx, ref); err != nil {
			return err
		}
		wh, err := q.GetDefaultWarehouse(ctx)
		if err != nil {
			return err
		}
		return fn(tx, q, wh)
	})
	var pe *pgconn.PgError
	switch {
	case !errors.As(err, &pe):
	case pe.Code == pgDeadlock || pe.Code == pgSerialization:
		return errors.Join(model.ErrRetryable, err)
	case pe.Code == "23514" && pe.ConstraintName == "inventory_reserved_check":
		return model.ErrBelowReserved
	case pe.Code == "22003": // on_hand sums past int32
		return bad("quantity too large")
	}
	return err
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// book appends the ledger row and then adds delta to the lot and its inventory row, as Restock does.
func book(ctx context.Context, q *sqlcdb.Queries, actor uuid.UUID, wh, sku, lot, reason, ref, note string, delta int32) error {
	by := actor.String()
	ins, err := q.InsertMovement(ctx, sqlcdb.InsertMovementParams{ID: newID(), WarehouseID: wh, SkuID: sku, LotID: &lot, Delta: delta, Reason: reason, RefID: ref, Note: optional(note), CreatedBy: &by})
	if err != nil {
		return err
	}
	if !ins { // the once-key holds only if this call's lines are distinct and the reference is new
		return errors.New("stock movement already booked")
	}
	if err := q.AddLotOnHand(ctx, sqlcdb.AddLotOnHandParams{ID: lot, Delta: delta}); err != nil {
		return err
	}
	return q.AddInventoryOnHand(ctx, sqlcdb.AddInventoryOnHandParams{WarehouseID: wh, SkuID: sku, Delta: delta})
}

// ReceiveStock implements service.AdminRepository. The inventory rows are locked in one statement first
// (§2.4); a receipt id seen before is a repeat when its lines are the same, else model.ErrStockRefReused.
func (r *Admin) ReceiveStock(ctx context.Context, actor uuid.UUID, receiptID, note string, lines []model.ReceiptLine) ([]model.SkuStock, error) {
	var skus []string
	for _, l := range lines {
		skus = append(skus, l.SkuID)
	}
	slices.Sort(skus)
	skus = slices.Compact(skus)
	err := r.stockTx(ctx, actor, reasonReceipt+receiptID, func(tx pgx.Tx, q *sqlcdb.Queries, wh string) error {
		kinds, err := q.SkuKinds(ctx, skus)
		if err != nil {
			return err
		}
		if len(kinds) != len(skus) {
			return bad("a SKU does not exist")
		}
		for _, k := range kinds {
			if k.IsBundle {
				return bad("a combo has no stock of its own")
			}
		}
		if err := q.InsertInventoryRows(ctx, sqlcdb.InsertInventoryRowsParams{WarehouseID: wh, SkuIds: skus}); err != nil {
			return err
		}
		if _, err := q.LockInventory(ctx, sqlcdb.LockInventoryParams{WarehouseID: wh, SkuIds: skus}); err != nil {
			return err
		}
		prior, err := q.ListMovementsByRef(ctx, sqlcdb.ListMovementsByRefParams{Reason: reasonReceipt, RefID: receiptID})
		if err != nil {
			return err
		}
		if len(prior) > 0 {
			return sameReceipt(prior, lines)
		}
		booked := make([]map[string]any, 0, len(lines))
		for _, l := range lines {
			if err := q.InsertLot(ctx, sqlcdb.InsertLotParams{ID: newID(), WarehouseID: wh, SkuID: l.SkuID, LotCode: l.LotCode, ExpiresOn: l.ExpiresOn}); err != nil {
				return err
			}
			lot, err := q.LockLotByCode(ctx, sqlcdb.LockLotByCodeParams{WarehouseID: wh, SkuID: l.SkuID, LotCode: l.LotCode})
			if err != nil {
				return err
			}
			if lot.ExpiresOn != l.ExpiresOn {
				return model.ErrLotExpiryMismatch
			}
			if err := book(ctx, q, actor, wh, l.SkuID, lot.ID, reasonReceipt, receiptID, note, l.Qty); err != nil {
				return err
			}
			booked = append(booked, map[string]any{"sku_id": l.SkuID, "lot_id": lot.ID, "lot_code": l.LotCode, "expires_on": l.ExpiresOn, "qty": l.Qty})
		}
		return record(ctx, tx, actor, "inventory.receipt", "inventory_receipt", receiptID, nil, map[string]any{"lines": booked})
	})
	if err != nil {
		return nil, err
	}
	return r.stockOf(ctx, skus)
}

// sameReceipt: a receipt id that booked lines before may be sent again only with exactly those lines.
func sameReceipt(prior []sqlcdb.ListMovementsByRefRow, lines []model.ReceiptLine) error {
	type booked struct {
		qty     int32
		expires string
	}
	want := make(map[[2]string]booked, len(lines))
	for _, l := range lines {
		want[[2]string{l.SkuID, l.LotCode}] = booked{l.Qty, l.ExpiresOn}
	}
	if len(prior) != len(want) {
		return model.ErrStockRefReused
	}
	for _, p := range prior {
		if want[[2]string{p.SkuID, p.LotCode}] != (booked{p.Delta, p.ExpiresOn}) {
			return model.ErrStockRefReused
		}
	}
	return nil
}

// AdjustStock implements service.AdminRepository: a lot whose on_hand is not the one counted from is
// model.ErrStockChanged, a repeated adjustment id with the same lines changes nothing.
func (r *Admin) AdjustStock(ctx context.Context, actor uuid.UUID, adjustmentID, note string, lines []model.StockCount) ([]model.SkuStock, error) {
	ids := make([]string, len(lines))
	for i, l := range lines {
		ids[i] = l.LotID
	}
	var skus []string
	err := r.stockTx(ctx, actor, reasonAdjustment+adjustmentID, func(tx pgx.Tx, q *sqlcdb.Queries, wh string) error {
		keys, err := q.LotKeys(ctx, ids) // a lot never changes its SKU: read before the locks
		if err != nil {
			return err
		}
		if len(keys) != len(ids) {
			return model.ErrNotFound
		}
		skuOf := make(map[string]string, len(keys))
		for _, k := range keys {
			if k.WarehouseID != wh {
				return bad("a lot is not in the default warehouse")
			}
			skuOf[k.ID] = k.SkuID
			skus = append(skus, k.SkuID)
		}
		slices.Sort(skus)
		skus = slices.Compact(skus)
		if locked, err := q.LockInventory(ctx, sqlcdb.LockInventoryParams{WarehouseID: wh, SkuIds: skus}); err != nil {
			return err
		} else if len(locked) != len(skus) { // a lot without its inventory row: counting it would split the two
			return errors.New("lot without an inventory row")
		}
		prior, err := q.ListMovementsByRef(ctx, sqlcdb.ListMovementsByRefParams{Reason: reasonAdjustment, RefID: adjustmentID})
		if err != nil {
			return err
		}
		if len(prior) > 0 {
			return sameCount(prior, lines)
		}
		lots, err := q.LockLotsByID(ctx, ids)
		if err != nil {
			return err
		}
		onHand, expired := make(map[string]int32, len(lots)), make(map[string]bool, len(lots))
		for _, l := range lots {
			onHand[l.ID], expired[l.ID] = l.OnHand, l.Expired
		}
		booked := []map[string]any{}
		lowered := map[string]bool{} // SKUs whose sellable (unexpired) stock this count lowers
		for _, l := range lines {
			if onHand[l.LotID] != l.Expected {
				return model.ErrStockChanged
			}
			if l.Counted == l.Expected {
				continue
			}
			if l.Counted > l.Expected && expired[l.LotID] { // expired stock cannot be sold: counting it up would only let orders reserve it
				return bad("an expired lot cannot be counted up")
			}
			if err := book(ctx, q, actor, wh, skuOf[l.LotID], l.LotID, reasonAdjustment, adjustmentID, note, l.Counted-l.Expected); err != nil {
				return err
			}
			if l.Counted < l.Expected && !expired[l.LotID] {
				lowered[skuOf[l.LotID]] = true
			}
			booked = append(booked, map[string]any{"sku_id": skuOf[l.LotID], "lot_id": l.LotID, "before": l.Expected, "after": l.Counted})
		}
		if len(booked) == 0 {
			return nil
		}
		// inventory_reserved_check compares reserved with on_hand, which includes expired lots, but Reserve and Commit only use
		// unexpired ones. Held orders must stay sellable: refuse a count that lowers a SKU's sellable stock under what is held.
		// Only a lowering count is judged: a lot that expired overnight may already have left less than is held, and that must
		// not block counts of other (or expired) lots.
		stock, err := q.SellableStock(ctx, sqlcdb.SellableStockParams{WarehouseID: wh, SkuIds: skus})
		if err != nil {
			return err
		}
		for _, s := range stock {
			if lowered[s.SkuID] && s.Sellable < s.Reserved {
				return model.ErrBelowReserved
			}
		}
		return record(ctx, tx, actor, "inventory.adjustment", "inventory_adjustment", adjustmentID, nil, map[string]any{"lines": booked})
	})
	if err != nil {
		return nil, err
	}
	return r.stockOf(ctx, skus)
}

// sameCount: an adjustment id that booked changes before may be sent again only with the same ones.
func sameCount(prior []sqlcdb.ListMovementsByRefRow, lines []model.StockCount) error {
	want := map[string]int32{}
	for _, l := range lines {
		if d := l.Counted - l.Expected; d != 0 {
			want[l.LotID] = d
		}
	}
	if len(prior) != len(want) {
		return model.ErrStockRefReused
	}
	for _, p := range prior {
		if want[p.LotID] != p.Delta {
			return model.ErrStockRefReused
		}
	}
	return nil
}

// GetProductStock implements service.AdminRepository.
func (r *Admin) GetProductStock(ctx context.Context, pid string) ([]model.SkuStock, error) {
	if ok, err := r.q.ProductExists(ctx, pid); err != nil {
		return nil, err
	} else if !ok {
		return nil, model.ErrNotFound
	}
	skus, err := r.q.ProductSkuIDs(ctx, pid)
	if err != nil {
		return nil, err
	}
	return r.stockOf(ctx, skus)
}

// stockOf is the default warehouse's stock of the SKUs, in their order, lots earliest expiry first. It reads
// after the commit, so it may include a concurrent writer's change as well.
func (r *Admin) stockOf(ctx context.Context, skus []string) ([]model.SkuStock, error) {
	inv, err := r.q.ListInventoryOf(ctx, skus)
	if err != nil {
		return nil, err
	}
	lots, err := r.q.ListLotsOf(ctx, skus)
	if err != nil {
		return nil, err
	}
	by := make(map[string]*model.SkuStock, len(inv))
	out := make([]model.SkuStock, len(skus))
	for i, s := range skus {
		out[i].SkuID = s
		by[s] = &out[i]
	}
	for _, i := range inv {
		by[i.SkuID].OnHand, by[i.SkuID].Reserved = i.OnHand, i.Reserved
	}
	for _, l := range lots {
		s := by[l.SkuID]
		s.Lots = append(s.Lots, model.StockLot{ID: l.ID, Code: l.LotCode, ExpiresOn: l.ExpiresOn, OnHand: l.OnHand, ReceivedAt: l.ReceivedAt})
	}
	return out, nil
}
