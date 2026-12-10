package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

const (
	maxStockLines = 100
	maxLineQty    = 99
	// DefaultSweepGrace is how long after expires_at (20 minutes) the sweeper still leaves a held
	// reservation to order, which releases it itself (docs/backend-plan.html §5.1): 60 minutes in all.
	DefaultSweepGrace = 40 * time.Minute
	sweepEvery        = time.Minute
	slowJobsEvery     = time.Hour      // expired-lot write-off and reconciliation
	itemsEvery        = 24 * time.Hour // the state of every product, for catalog-items.v1
)

// InventoryRepository is what Catalog needs from stock storage (docs/database-design.html §2.4).
// Writes are idempotent per order and all-or-nothing; a deadlock or serialization failure is
// model.ErrRetryable.
type InventoryRepository interface {
	// Availability returns the units buyable now of each existing SKU among skuIDs (at most 99
	// each; a combo is limited by its scarcest component).
	Availability(ctx context.Context, skuIDs []string) ([]model.StockLine, error)
	// Reserve holds the lines (combos expanded, duplicate SKUs summed) or returns model.ErrOutOfStock.
	Reserve(ctx context.Context, orderID string, lines []model.StockLine) error
	// Release frees the order's held stock.
	Release(ctx context.Context, orderID string) error
	// Commit sells the order's held stock from unexpired lots: model.ErrReservationExpired,
	// model.ErrNotFound or model.ErrOutOfStock when it cannot.
	Commit(ctx context.Context, orderID string) error
	// Restock returns the order's stock to the lots it came from, or model.ErrNotFound.
	Restock(ctx context.Context, orderID string) error
	// LotOrders returns the orders that received stock from the lot.
	LotOrders(ctx context.Context, lotID string) ([]model.LotOrder, error)
	// StaleHeldOrders returns the orders whose held reservation expired more than grace ago.
	StaleHeldOrders(ctx context.Context, grace time.Duration) ([]string, error)
	// ExpiredLots returns the expired lots that still have stock.
	ExpiredLots(ctx context.Context) ([]model.ExpiredLot, error)
	// WriteOffLot writes off the lot's unreserved stock and returns what remains in it.
	WriteOffLot(ctx context.Context, lot model.ExpiredLot) (left int, err error)
	// Reconcile returns every inventory row breaking reserved = Σ HELD or on_hand = Σ lots.
	Reconcile(ctx context.Context) ([]model.StockMismatch, error)
}

// GetAvailability tells how many of each SKU can be bought now, for cart's advice; Reserve is
// what decides at checkout. Unknown SKU ids are left out.
func (c *Catalog) GetAvailability(ctx context.Context, skuIDs []string) ([]model.StockLine, error) {
	ids, err := checkBatch("SKU", skuIDs)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	out, err := c.repos.Inventory.Availability(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("availability of %d SKUs: %w", len(ids), err)
	}
	return out, nil
}

// Reserve holds stock for an order for 20 minutes. A line may be a combo; the same SKU may
// appear in several lines. Calling it again for the same order is safe: it holds nothing twice,
// and revives a reservation that was released.
func (c *Catalog) Reserve(ctx context.Context, orderID string, lines []model.StockLine) error {
	if err := checkID("order", orderID); err != nil {
		return err
	}
	if len(lines) == 0 || len(lines) > maxStockLines {
		return fmt.Errorf("%w: %d stock lines (want 1–%d)", model.ErrInvalidArgument, len(lines), maxStockLines)
	}
	norm := make([]model.StockLine, len(lines))
	for i, l := range lines {
		if err := checkID("SKU", l.SkuID); err != nil {
			return err
		}
		if l.Qty < 1 || l.Qty > maxLineQty {
			return fmt.Errorf("%w: quantity %d (want 1–%d)", model.ErrInvalidArgument, l.Qty, maxLineQty)
		}
		norm[i] = model.StockLine{SkuID: strings.ToLower(l.SkuID), Qty: l.Qty}
	}
	if err := c.repos.Inventory.Reserve(ctx, strings.ToLower(orderID), norm); err != nil {
		return fmt.Errorf("reserve for order %s: %w", orderID, err)
	}
	return nil
}

// Release frees the order's held stock; calling it again, or for an unknown order, does nothing.
func (c *Catalog) Release(ctx context.Context, orderID string) error {
	return c.orderOp(ctx, "release", orderID, c.repos.Inventory.Release)
}

// Commit sells the stock held for a paid order. model.ErrReservationExpired means the hold was
// released: Reserve again, then Commit (docs/backend-plan.html §5.1).
func (c *Catalog) Commit(ctx context.Context, orderID string) error {
	return c.orderOp(ctx, "commit", orderID, c.repos.Inventory.Commit)
}

// Restock puts a returned order's stock back, once.
func (c *Catalog) Restock(ctx context.Context, orderID string) error {
	return c.orderOp(ctx, "restock", orderID, c.repos.Inventory.Restock)
}

func (c *Catalog) orderOp(ctx context.Context, name, orderID string, op func(context.Context, string) error) error {
	if err := checkID("order", orderID); err != nil {
		return err
	}
	if err := op(ctx, strings.ToLower(orderID)); err != nil {
		return fmt.Errorf("%s order %s: %w", name, orderID, err)
	}
	return nil
}

// LotOrders answers "which orders received lot X" (for a recall).
func (c *Catalog) LotOrders(ctx context.Context, lotID string) ([]model.LotOrder, error) {
	if err := checkID("lot", lotID); err != nil {
		return nil, err
	}
	out, err := c.repos.Inventory.LotOrders(ctx, strings.ToLower(lotID))
	if err != nil {
		return nil, fmt.Errorf("orders of lot %s: %w", lotID, err)
	}
	return out, nil
}

// SweepReservations releases every order whose hold expired more than grace ago — a safety
// net for an `order` that died before it released or committed. Each order has its own
// transaction. No locking between instances: Release is idempotent, so two sweeping the same
// order is harmless. shortcut: no leader election, at most 500 orders a run.
func (c *Catalog) SweepReservations(ctx context.Context, grace time.Duration, log *slog.Logger) (released int, err error) {
	ids, err := c.repos.Inventory.StaleHeldOrders(ctx, grace)
	if err != nil {
		return 0, fmt.Errorf("find stale reservations: %w", err)
	}
	for _, id := range ids {
		if err := c.repos.Inventory.Release(ctx, id); err != nil {
			log.Warn("sweeper could not release order", "order_id", id, "error", err) // next run retries
			continue
		}
		released++
	}
	return released, nil
}

// WriteOffExpiredLots writes expired lots off on_hand. Stock still reserved stays in its lot
// (WARN), and is written off by a later run once the reservations are gone.
func (c *Catalog) WriteOffExpiredLots(ctx context.Context, log *slog.Logger) (lots int, err error) {
	expired, err := c.repos.Inventory.ExpiredLots(ctx)
	if err != nil {
		return 0, fmt.Errorf("find expired lots: %w", err)
	}
	for _, lot := range expired {
		left, err := c.repos.Inventory.WriteOffLot(ctx, lot)
		switch {
		case err != nil:
			log.Warn("expired lot write-off failed", "lot_id", lot.ID, "error", err)
		case left > 0:
			log.Warn("expired lot still holds reserved stock", "lot_id", lot.ID, "sku_id", lot.SkuID, "left", left)
		default:
			lots++
		}
	}
	return lots, nil
}

// ReconcileInventory logs, at ERROR, every inventory row that breaks an invariant (alerting is B10).
func (c *Catalog) ReconcileInventory(ctx context.Context, log *slog.Logger) error {
	bad, err := c.repos.Inventory.Reconcile(ctx)
	if err != nil {
		return fmt.Errorf("reconcile inventory: %w", err)
	}
	for _, m := range bad {
		log.Error("inventory invariant broken", "invariant", m.Invariant, "warehouse_id", m.WarehouseID, "sku_id", m.SkuID, "actual", m.Actual, "expected", m.Expected)
	}
	return nil
}

// RunInventoryJobs sweeps reservations and refreshes the product list's price every minute;
// hourly it writes off expired lots and reconciles. It runs until ctx is cancelled.
// A failing job is logged and tried again at its next tick.
func (c *Catalog) RunInventoryJobs(ctx context.Context, log *slog.Logger, grace time.Duration) {
	tick := time.NewTicker(sweepEvery)
	defer tick.Stop()
	slowAt := time.Time{}  // zero: the slow jobs run on the first tick
	itemsAt := time.Time{} // the same for the daily pass over every product
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if n, err := c.SweepReservations(ctx, grace, log); err != nil {
				log.Warn("reservation sweep failed", "error", err)
			} else if n > 0 {
				log.Info("released stale reservations", "orders", n)
			}
			if err := c.RefreshListing(ctx, log); err != nil {
				log.Warn("listing refresh failed", "error", err)
			}
			if _, err := c.repos.Listing.PublishStockChanges(ctx, now.Add(-2*sweepEvery)); err != nil {
				log.Warn("product stock events failed", "error", err)
			}
			if now.Sub(itemsAt) >= itemsEvery {
				itemsAt = now
				if run, err := c.repos.Listing.PublishAllItems(ctx); err != nil {
					log.Warn("product events for every product failed", "error", err)
				} else if run.Rows > 0 {
					log.Info("wrote the state of every product", "products", run.Rows)
				}
			}
			if now.Sub(slowAt) < slowJobsEvery {
				continue
			}
			slowAt = now
			if n, err := c.WriteOffExpiredLots(ctx, log); err != nil {
				log.Warn("expired lot write-off failed", "error", err)
			} else if n > 0 {
				log.Info("wrote off expired lots", "lots", n)
			}
			if err := c.ReconcileInventory(ctx, log); err != nil {
				log.Warn("inventory reconciliation failed", "error", err)
			}
		}
	}
}
