package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

// Movement reasons (inventory_movements.reason).
const (
	reasonSale      = "SALE"
	reasonRestock   = "RETURN_RESTOCK"
	reasonWriteOff  = "EXPIRED_WRITE_OFF"
	pgDeadlock      = "40P01"
	pgSerialization = "40001"
)

// Inventory implements service.InventoryRepository. Every write is one transaction whose first
// statement locks its inventory rows ORDER BY sku_id (queries/inventory.sql).
// shortcut: default warehouse only; Commit/Release/Restock follow the reservation's own, and
// picking the nearest of several warehouses is for when a second one exists.
type Inventory struct {
	pool *pgxpool.Pool // not a DBTX: transactions are begun here
	q    *sqlcdb.Queries
}

// NewInventory uses the pool.
func NewInventory(pool *pgxpool.Pool) *Inventory {
	return &Inventory{pool: pool, q: sqlcdb.New(pool)}
}

// inTx runs fn in a transaction; a deadlock or serialization failure becomes model.ErrRetryable.
func (r *Inventory) inTx(ctx context.Context, fn func(q *sqlcdb.Queries) error) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error { return fn(r.q.WithTx(tx)) })
	var pe *pgconn.PgError
	if errors.As(err, &pe) && (pe.Code == pgDeadlock || pe.Code == pgSerialization) {
		return fmt.Errorf("%w: %w", model.ErrRetryable, err)
	}
	return err
}

// Availability returns the units buyable now of each existing SKU among skuIDs, at most 99 each.
func (r *Inventory) Availability(ctx context.Context, skuIDs []string) ([]model.StockLine, error) {
	rows, err := r.q.GetAvailability(ctx, skuIDs)
	if err != nil {
		return nil, fmt.Errorf("query availability: %w", err)
	}
	out := make([]model.StockLine, len(rows))
	for i, row := range rows {
		out[i] = model.StockLine{SkuID: row.SkuID, Qty: int(row.Available)}
	}
	return out, nil
}

// Reserve holds the lines for the order, expanding combos into their components and summing
// duplicate SKUs (the reservation is keyed on (order, SKU)). Idempotent; all or nothing.
func (r *Inventory) Reserve(ctx context.Context, orderID string, lines []model.StockLine) error {
	return r.inTx(ctx, func(q *sqlcdb.Queries) error {
		wh, err := q.GetDefaultWarehouse(ctx)
		if err != nil {
			return fmt.Errorf("default warehouse: %w", err)
		}
		need, err := expand(ctx, q, lines)
		if err != nil {
			return err
		}
		skus := make([]string, 0, len(need))
		for sku := range need {
			skus = append(skus, sku)
		}
		slices.Sort(skus)
		qtys := make([]int32, len(skus))
		for i, sku := range skus {
			qtys[i] = need[sku]
		}
		locked, err := q.LockInventory(ctx, sqlcdb.LockInventoryParams{WarehouseID: wh, SkuIds: skus})
		if err != nil {
			return fmt.Errorf("lock inventory: %w", err)
		}
		if len(locked) < len(skus) { // a SKU with no inventory row has no stock (else: FK violation below)
			return fmt.Errorf("%d of %d SKUs have no inventory: %w", len(skus)-len(locked), len(skus), model.ErrOutOfStock)
		}
		if err := sameLines(ctx, q, orderID, need); err != nil {
			return err
		}
		res, err := q.ReserveStock(ctx, sqlcdb.ReserveStockParams{SkuIds: skus, Qtys: qtys, OrderID: orderID, WarehouseID: wh})
		if err != nil {
			return fmt.Errorf("reserve stock: %w", err)
		}
		if res.Reserved < res.Touched {
			return fmt.Errorf("%d of %d SKUs short: %w", res.Touched-res.Reserved, res.Touched, model.ErrOutOfStock)
		}
		return nil
	})
}

// sameLines refuses a retry that changes what the order holds: ReserveStock leaves HELD and
// COMMITTED reservations as they are, so "success" would hide the old quantities.
func sameLines(ctx context.Context, q *sqlcdb.Queries, orderID string, need map[string]int32) error {
	held, err := q.OrderReservations(ctx, orderID)
	if err != nil {
		return fmt.Errorf("read reservations: %w", err)
	}
	if len(held) == 0 {
		return nil
	}
	if len(held) != len(need) {
		return fmt.Errorf("%w: order_id reused with different lines", model.ErrInvalidArgument)
	}
	for _, h := range held {
		if need[h.SkuID] != h.Qty {
			return fmt.Errorf("%w: order_id reused with different lines", model.ErrInvalidArgument)
		}
	}
	return nil
}

// expand turns the requested lines into SKU → quantity of plain SKUs: a combo becomes its
// components × quantity. Nested combos, inactive SKUs and unknown SKUs are invalid arguments.
func expand(ctx context.Context, q *sqlcdb.Queries, lines []model.StockLine) (map[string]int32, error) {
	asked := map[string]int64{}
	ids := make([]string, 0, len(lines))
	for _, l := range lines {
		if _, ok := asked[l.SkuID]; !ok {
			ids = append(ids, l.SkuID)
		}
		asked[l.SkuID] += int64(l.Qty)
	}
	rows, err := q.GetStockSkus(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read SKUs: %w", err)
	}
	total := map[string]int64{}
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row.SkuID] = true
		if !row.Sellable {
			return nil, fmt.Errorf("%w: SKU %s is not for sale", model.ErrInvalidArgument, row.SkuID)
		}
		switch {
		case !row.IsBundle:
			total[row.SkuID] += asked[row.SkuID]
		case row.ComponentSkuID == nil:
			return nil, fmt.Errorf("%w: combo %s has no components", model.ErrInvalidArgument, row.SkuID)
		case row.ComponentIsBundle || !row.ComponentSellable:
			return nil, fmt.Errorf("%w: combo %s has a nested combo or a component not for sale", model.ErrInvalidArgument, row.SkuID)
		default:
			total[*row.ComponentSkuID] += asked[row.SkuID] * int64(row.ComponentQty)
		}
	}
	out := make(map[string]int32, len(total))
	for _, id := range ids {
		if !seen[id] {
			return nil, fmt.Errorf("%w: unknown SKU %s", model.ErrInvalidArgument, id)
		}
	}
	for sku, n := range total {
		if n > math.MaxInt32 {
			return nil, fmt.Errorf("%w: %d of SKU %s is too many", model.ErrInvalidArgument, n, sku)
		}
		out[sku] = int32(n) // #nosec G115 -- n <= MaxInt32 checked above
	}
	return out, nil
}

// Release frees what the order holds. Idempotent; an unknown order frees nothing.
func (r *Inventory) Release(ctx context.Context, orderID string) error {
	return r.inTx(ctx, func(q *sqlcdb.Queries) error {
		if _, err := q.LockOrderInventory(ctx, orderID); err != nil {
			return fmt.Errorf("lock inventory: %w", err)
		}
		if err := q.ReleaseReservations(ctx, orderID); err != nil {
			return fmt.Errorf("release reservations: %w", err)
		}
		return nil
	})
}

// Commit turns the order's held stock into a sale and takes it from unexpired lots, earliest
// expiry first. It succeeds when every reservation of the order is HELD (now committed) or
// already COMMITTED; a RELEASED one — also next to committed ones, which the sweeper cannot
// produce since it releases whole orders — is model.ErrReservationExpired with nothing
// changed. No reservation at all is model.ErrNotFound; too few unexpired lots is model.ErrOutOfStock.
func (r *Inventory) Commit(ctx context.Context, orderID string) error {
	return r.inTx(ctx, func(q *sqlcdb.Queries) error {
		if _, err := q.LockOrderInventory(ctx, orderID); err != nil {
			return fmt.Errorf("lock inventory: %w", err)
		}
		committed, err := q.CommitReservations(ctx, orderID)
		if err != nil {
			return fmt.Errorf("commit reservations: %w", err)
		}
		statuses, err := q.ReservationStatuses(ctx, orderID)
		if err != nil {
			return fmt.Errorf("read reservation statuses: %w", err)
		}
		switch {
		case len(statuses) == 0:
			return fmt.Errorf("order %s has no reservation: %w", orderID, model.ErrNotFound)
		case slices.Contains(statuses, "RELEASED"):
			return fmt.Errorf("order %s: %w", orderID, model.ErrReservationExpired)
		}
		for _, c := range committed {
			if err := allocateFEFO(ctx, q, orderID, c); err != nil {
				return err
			}
		}
		return nil
	})
}

// allocateFEFO takes c.Qty from the SKU's unexpired lots. The lot is only decremented once the
// allocation and the movement are written, so a failure never leaves stock unaccounted for.
func allocateFEFO(ctx context.Context, q *sqlcdb.Queries, orderID string, c sqlcdb.CommitReservationsRow) error {
	lots, err := q.LockFefoLots(ctx, sqlcdb.LockFefoLotsParams{WarehouseID: c.WarehouseID, SkuID: c.SkuID})
	if err != nil {
		return fmt.Errorf("lock lots of SKU %s: %w", c.SkuID, err)
	}
	left := c.Qty
	for _, lot := range lots {
		if left == 0 {
			break
		}
		take := min(left, lot.OnHand)
		if err := q.InsertLotAllocation(ctx, sqlcdb.InsertLotAllocationParams{OrderID: orderID, LotID: lot.ID, Qty: take}); err != nil {
			return fmt.Errorf("allocate lot %s: %w", lot.ID, err)
		}
		if _, err := movement(ctx, q, c.WarehouseID, c.SkuID, &lot.ID, -take, reasonSale, orderID); err != nil {
			return err
		}
		if err := q.AddLotOnHand(ctx, sqlcdb.AddLotOnHandParams{ID: lot.ID, Delta: -take}); err != nil {
			return fmt.Errorf("decrement lot %s: %w", lot.ID, err)
		}
		left -= take
	}
	if left > 0 {
		return fmt.Errorf("SKU %s: %d short of unexpired stock: %w", c.SkuID, left, model.ErrOutOfStock)
	}
	return nil
}

// movement appends a ledger row, reporting false when that exact one already exists.
func movement(ctx context.Context, q *sqlcdb.Queries, wh, sku string, lot *string, delta int32, reason, ref string) (bool, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return false, fmt.Errorf("new movement id: %w", err)
	}
	inserted, err := q.InsertMovement(ctx, sqlcdb.InsertMovementParams{
		ID: id.String(), WarehouseID: wh, SkuID: sku, LotID: lot, Delta: delta, Reason: reason, RefID: ref,
	})
	if err != nil {
		return false, fmt.Errorf("record %s movement: %w", reason, err)
	}
	return inserted, nil
}

// Restock puts a returned order's stock back into the exact lots it came from, once per lot
// (the movement's once-key). A lot that has expired meanwhile is not restocked: the return
// and an EXPIRED_WRITE_OFF are both recorded and on_hand stays, so the ledger still sums to
// the lot. An order with no allocation is model.ErrNotFound.
func (r *Inventory) Restock(ctx context.Context, orderID string) error {
	return r.inTx(ctx, func(q *sqlcdb.Queries) error {
		if _, err := q.LockAllocatedInventory(ctx, orderID); err != nil {
			return fmt.Errorf("lock inventory: %w", err)
		}
		lots, err := q.LockAllocatedLots(ctx, orderID)
		if err != nil {
			return fmt.Errorf("lock lots: %w", err)
		}
		if len(lots) == 0 {
			return fmt.Errorf("order %s has no allocation: %w", orderID, model.ErrNotFound)
		}
		for _, l := range lots {
			inserted, err := movement(ctx, q, l.WarehouseID, l.SkuID, &l.LotID, l.Qty, reasonRestock, orderID)
			if err != nil {
				return err
			}
			if !inserted {
				continue
			}
			if l.Expired {
				if _, err := movement(ctx, q, l.WarehouseID, l.SkuID, &l.LotID, -l.Qty, reasonWriteOff, orderID); err != nil {
					return err
				}
				continue
			}
			if err := q.AddLotOnHand(ctx, sqlcdb.AddLotOnHandParams{ID: l.LotID, Delta: l.Qty}); err != nil {
				return fmt.Errorf("restock lot %s: %w", l.LotID, err)
			}
			if err := q.AddInventoryOnHand(ctx, sqlcdb.AddInventoryOnHandParams{WarehouseID: l.WarehouseID, SkuID: l.SkuID, Delta: l.Qty}); err != nil {
				return fmt.Errorf("restock inventory of SKU %s: %w", l.SkuID, err)
			}
		}
		return nil
	})
}

// LotOrders returns the orders that received stock from the lot, oldest first.
func (r *Inventory) LotOrders(ctx context.Context, lotID string) ([]model.LotOrder, error) {
	rows, err := r.q.LotOrders(ctx, lotID)
	if err != nil {
		return nil, fmt.Errorf("query orders of lot %s: %w", lotID, err)
	}
	out := make([]model.LotOrder, len(rows))
	for i, row := range rows {
		out[i] = model.LotOrder{OrderID: row.OrderID, Qty: int(row.Qty)}
	}
	return out, nil
}

// StaleHeldOrders returns up to 500 orders holding stock whose reservation expired more than grace ago.
func (r *Inventory) StaleHeldOrders(ctx context.Context, grace time.Duration) ([]string, error) {
	ids, err := r.q.StaleHeldOrders(ctx, grace.Seconds())
	if err != nil {
		return nil, fmt.Errorf("query stale reservations: %w", err)
	}
	return ids, nil
}

// ExpiredLots returns up to 500 expired lots that still have stock.
func (r *Inventory) ExpiredLots(ctx context.Context) ([]model.ExpiredLot, error) {
	rows, err := r.q.ExpiredLots(ctx)
	if err != nil {
		return nil, fmt.Errorf("query expired lots: %w", err)
	}
	out := make([]model.ExpiredLot, len(rows))
	for i, row := range rows {
		out[i] = model.ExpiredLot{ID: row.ID, WarehouseID: row.WarehouseID, SkuID: row.SkuID}
	}
	return out, nil
}

// WriteOffLot removes an expired lot's stock from on_hand and returns how much it left in the
// lot: reserved stock cannot go (reserved ≤ on_hand), so only the unreserved part is written
// off and the rest waits for the next run. Each write-off has its own movement ref_id, since
// ref_id = lot_id would make the second, partial one a silent no-op; concurrent runs
// serialize on the row locks and the loser finds the lot empty.
func (r *Inventory) WriteOffLot(ctx context.Context, lot model.ExpiredLot) (left int, err error) {
	err = r.inTx(ctx, func(q *sqlcdb.Queries) error {
		inv, err := q.LockInventoryRow(ctx, sqlcdb.LockInventoryRowParams{WarehouseID: lot.WarehouseID, SkuID: lot.SkuID})
		if err != nil {
			return fmt.Errorf("lock inventory: %w", err)
		}
		onHand, err := q.LockExpiredLot(ctx, lot.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // another instance got there first, or the lot is no longer expired
		}
		if err != nil {
			return fmt.Errorf("lock lot: %w", err)
		}
		n := min(onHand, inv.OnHand-inv.Reserved)
		left = int(onHand - max(n, 0))
		if n <= 0 {
			return nil
		}
		ref, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("new write-off id: %w", err)
		}
		if _, err := movement(ctx, q, lot.WarehouseID, lot.SkuID, &lot.ID, -n, reasonWriteOff, ref.String()); err != nil {
			return err
		}
		if err := q.AddLotOnHand(ctx, sqlcdb.AddLotOnHandParams{ID: lot.ID, Delta: -n}); err != nil {
			return fmt.Errorf("write off lot %s: %w", lot.ID, err)
		}
		if err := q.AddInventoryOnHand(ctx, sqlcdb.AddInventoryOnHandParams{WarehouseID: lot.WarehouseID, SkuID: lot.SkuID, Delta: -n}); err != nil {
			return fmt.Errorf("write off inventory of SKU %s: %w", lot.SkuID, err)
		}
		return nil
	})
	return left, err
}

// Reconcile reports every inventory row breaking reserved = Σ HELD qty or on_hand = Σ lot on_hand,
// each invariant checked in one statement (one snapshot, so in-flight writes never show as drift).
// shortcut: scans all of inventory, fine for tens of thousands of rows, then restrict to recently updated rows.
func (r *Inventory) Reconcile(ctx context.Context) ([]model.StockMismatch, error) {
	var out []model.StockMismatch
	reserved, err := r.q.ReservedMismatches(ctx)
	if err != nil {
		return nil, fmt.Errorf("check reserved: %w", err)
	}
	for _, m := range reserved {
		out = append(out, model.StockMismatch{Invariant: "reserved", WarehouseID: m.WarehouseID, SkuID: m.SkuID, Actual: m.Actual, Expected: m.Expected})
	}
	onHand, err := r.q.OnHandMismatches(ctx)
	if err != nil {
		return nil, fmt.Errorf("check on_hand: %w", err)
	}
	for _, m := range onHand {
		out = append(out, model.StockMismatch{Invariant: "on_hand", WarehouseID: m.WarehouseID, SkuID: m.SkuID, Actual: m.Actual, Expected: m.Expected})
	}
	return out, nil
}
