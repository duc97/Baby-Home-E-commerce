package repository_test

import (
	"context"
	"errors"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// Availability must agree with Reserve: n reported means Reserve(n) wins and Reserve(n+1) is out of stock.
func TestAvailability(t *testing.T) {
	f := newInvFx(t)
	ctx := context.Background()
	held := f.plain(10)
	f.reserve(newOrder(), line(held, 4))
	inactiveComp := f.plain(50)
	f.exec(`UPDATE skus SET is_active = false WHERE id = $1`, inactiveComp)
	inactiveCombo := f.bundle(map[string]int{f.plain(10): 1})
	f.exec(`UPDATE skus SET is_active = false WHERE id = $1`, inactiveCombo)
	reservedPart := f.plain(10)
	f.reserve(newOrder(), line(reservedPart, 4))

	cases := []struct {
		name string
		sku  string
		want int
		// Reserve refuses an unsellable or empty combo as invalid, not as out of stock.
		refused error
	}{
		{"plain", f.plain(7), 7, model.ErrOutOfStock},
		{"reserved stock is not available", held, 6, model.ErrOutOfStock},
		{"expired lots do not count", f.sku(lotSpec{"OLD", -1, 5}, lotSpec{"NEW", 30, 3}), 3, model.ErrOutOfStock},
		{"lot expiring today is gone", f.sku(lotSpec{"TODAY", 0, 5}), 0, model.ErrOutOfStock},
		{"no inventory row", f.plainSku(false), 0, model.ErrOutOfStock},
		{"capped at 99", f.plain(500), 99, nil},
		{"combo: scarcest component decides", f.bundle(map[string]int{f.plain(10): 2, f.plain(7): 1}), 5, model.ErrOutOfStock},
		{"combo with an unsellable component", f.bundle(map[string]int{f.plain(10): 1, inactiveComp: 1}), 0, model.ErrInvalidArgument},
		{"combo rounds down", f.bundle(map[string]int{f.plain(7): 2}), 3, model.ErrOutOfStock},
		{"combo counts a component's reserved stock", f.bundle(map[string]int{reservedPart: 2}), 3, model.ErrOutOfStock},
		{"inactive combo", inactiveCombo, 0, model.ErrInvalidArgument},
		{"combo with no components", f.plainSku(true), 0, model.ErrInvalidArgument},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := f.inv.Availability(ctx, []string{c.sku})
			if err != nil || len(got) != 1 || got[0].Qty != c.want {
				t.Fatalf("Availability = %v, %v; want %d", got, err, c.want)
			}
			if c.want > 0 {
				f.reserve(newOrder(), line(c.sku, c.want))
			}
			if c.want < 99 {
				if err := f.inv.Reserve(ctx, newOrder(), []model.StockLine{line(c.sku, c.want+1)}); !errors.Is(err, c.refused) {
					t.Errorf("Reserve(%d) = %v, want %v", c.want+1, err, c.refused)
				}
			}
		})
	}

	t.Run("many SKUs in one call, one row each", func(t *testing.T) {
		a, b := f.plain(2), f.plain(3)
		got, err := f.inv.Availability(ctx, []string{a, b, f.bundle(map[string]int{a: 1, b: 1})})
		if err != nil || len(got) != 3 {
			t.Fatalf("got %v, %v", got, err)
		}
	})

	t.Run("unknown SKU is left out", func(t *testing.T) {
		if got, err := f.inv.Availability(ctx, []string{newOrder()}); err != nil || len(got) != 0 {
			t.Errorf("got %v, %v", got, err)
		}
	})
}
