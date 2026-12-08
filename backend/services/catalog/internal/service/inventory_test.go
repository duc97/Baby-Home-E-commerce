package service_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

type fakeInventory struct {
	service.InventoryRepository // methods a test does not use panic
	reserved                    []model.StockLine
	order                       string
	stale                       []string
	released                    []string
	failRelease                 string
}

func (f *fakeInventory) Reserve(_ context.Context, order string, lines []model.StockLine) error {
	f.order, f.reserved = order, lines
	return nil
}

func (f *fakeInventory) Release(_ context.Context, order string) error {
	if order == f.failRelease {
		return model.ErrRetryable
	}
	f.released = append(f.released, order)
	return nil
}

func (f *fakeInventory) Commit(_ context.Context, order string) error { f.order = order; return nil }

func (f *fakeInventory) StaleHeldOrders(context.Context, time.Duration) ([]string, error) {
	return f.stale, nil
}

const (
	uuidA = "0192F5A0-0000-7000-8000-00000000000A"
	uuidB = "0192f5a0-0000-7000-8000-00000000000b"
)

func TestInventoryValidation(t *testing.T) {
	f := &fakeInventory{}
	c := service.NewCatalog(service.Repositories{Inventory: f}, nil)
	ctx := context.Background()
	many := make([]model.StockLine, 101)
	for i := range many {
		many[i] = model.StockLine{SkuID: uuidB, Qty: 1}
	}
	for name, tc := range map[string]struct {
		order string
		lines []model.StockLine
	}{
		"order not a UUID": {"x", []model.StockLine{{SkuID: uuidB, Qty: 1}}},
		"no lines":         {uuidA, nil},
		"101 lines":        {uuidA, many},
		"SKU not a UUID":   {uuidA, []model.StockLine{{SkuID: "x", Qty: 1}}},
		"quantity 0":       {uuidA, []model.StockLine{{SkuID: uuidB, Qty: 0}}},
		"quantity 100":     {uuidA, []model.StockLine{{SkuID: uuidB, Qty: 100}}},
	} {
		if err := c.Reserve(ctx, tc.order, tc.lines); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if f.reserved != nil {
		t.Fatal("an invalid request reached the repository")
	}
	if err := c.Reserve(ctx, uuidA, []model.StockLine{{SkuID: uuidA, Qty: 99}}); err != nil {
		t.Fatal(err)
	}
	if f.order != strings.ToLower(uuidA) || f.reserved[0].SkuID != strings.ToLower(uuidA) {
		t.Errorf("ids not lowercased: %s %+v", f.order, f.reserved)
	}
	for name, op := range map[string]func(context.Context, string) error{"release": c.Release, "commit": c.Commit, "restock": c.Restock} {
		if err := op(ctx, "x"); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := c.LotOrders(ctx, "x"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("LotOrders: err = %v", err)
	}
}

func TestSweepContinuesPastAFailure(t *testing.T) {
	f := &fakeInventory{stale: []string{"o1", "o2", "o3"}, failRelease: "o2"}
	c := service.NewCatalog(service.Repositories{Inventory: f}, nil)
	n, err := c.SweepReservations(context.Background(), time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil || n != 2 || len(f.released) != 2 {
		t.Errorf("released %d (%v), err = %v", n, f.released, err)
	}
}
