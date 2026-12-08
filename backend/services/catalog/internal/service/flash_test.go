package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

type flashRepo struct{ got []model.FlashPrice }

func (r *flashRepo) ScheduleFlashSale(_ context.Context, _ string, items []model.FlashPrice, _, _ time.Time) error {
	r.got = items
	return nil
}
func (*flashRepo) EndFlashSale(context.Context, string, string) error { return nil }

func TestScheduleFlashSaleChecksAndSortsItsInput(t *testing.T) {
	repo := &flashRepo{}
	c := service.NewCatalog(service.Repositories{Flash: repo}, time.Now)
	ctx, now := context.Background(), time.Now()
	const id, s1, s2 = "0197a000-0000-7000-8000-000000000001", "0197a000-0000-7000-8000-0000000000a1", "0197a000-0000-7000-8000-0000000000b2"
	for name, tc := range map[string]struct {
		id    string
		items []model.FlashPrice
		end   time.Time
	}{
		"bad sale id":       {"x", []model.FlashPrice{{SkuID: s1, Price: 1}}, now.Add(time.Hour)},
		"no items":          {id, nil, now.Add(time.Hour)},
		"bad SKU id":        {id, []model.FlashPrice{{SkuID: "x", Price: 1}}, now.Add(time.Hour)},
		"zero price":        {id, []model.FlashPrice{{SkuID: s1}}, now.Add(time.Hour)},
		"duplicate SKU":     {id, []model.FlashPrice{{SkuID: s1, Price: 1}, {SkuID: s1, Price: 2}}, now.Add(time.Hour)},
		"ends before start": {id, []model.FlashPrice{{SkuID: s1, Price: 1}}, now.Add(-time.Hour)},
	} {
		if err := c.ScheduleFlashSale(ctx, tc.id, tc.items, now, tc.end); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v, want invalid argument", name, err)
		}
	}
	if err := c.ScheduleFlashSale(ctx, id, []model.FlashPrice{{SkuID: s2, Price: 5}, {SkuID: s1, Price: 6}}, now, now.Add(time.Hour)); err != nil || repo.got[0].SkuID != s1 {
		t.Errorf("valid: %v, handed over %v, want sorted by SKU id", err, repo.got)
	}
}
