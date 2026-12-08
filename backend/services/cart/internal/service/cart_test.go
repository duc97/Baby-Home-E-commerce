package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/service"
)

const (
	user    = "00000000-0000-7000-8000-000000000001"
	sku     = "00000000-0000-7000-8000-0000000000a1"
	sku2    = "00000000-0000-7000-8000-0000000000a2"
	product = "00000000-0000-7000-8000-0000000000e1"
)

// fakeStore keeps one user's lines and applies decide like the repository does: all or nothing.
type fakeStore struct {
	lines    []model.Line
	merged   map[string]bool
	wishlist []string
}

func (f *fakeStore) Lines(context.Context, string) ([]model.Line, error) {
	return slices.Clone(f.lines), nil
}

func (f *fakeStore) Apply(_ context.Context, _, skuID string, price int64, decide func([]model.Line) (int32, error)) error {
	qty, err := decide(slices.Clone(f.lines))
	if err != nil {
		return err
	}
	f.lines = slices.DeleteFunc(f.lines, func(l model.Line) bool { return l.SkuID == skuID })
	if qty > 0 {
		f.lines = append(f.lines, model.Line{SkuID: skuID, Qty: qty, UnitPriceSeen: price})
	}
	return nil
}

// Merge records the guest cart ids like the repository does, for every user alike.
func (f *fakeStore) Merge(_ context.Context, _, guestID string, decide func([]model.Line) []model.Line) (bool, error) {
	if f.merged[guestID] {
		return false, nil
	}
	if f.merged == nil {
		f.merged = map[string]bool{}
	}
	f.merged[guestID] = true
	for _, w := range decide(slices.Clone(f.lines)) {
		f.lines = slices.DeleteFunc(f.lines, func(l model.Line) bool { return l.SkuID == w.SkuID })
		f.lines = append(f.lines, w)
	}
	return true, nil
}

func (f *fakeStore) AddWishlist(_ context.Context, _, productID string) error {
	if !slices.Contains(f.wishlist, productID) {
		f.wishlist = append(f.wishlist, productID)
	}
	return nil
}

func (f *fakeStore) RemoveWishlist(_ context.Context, _, productID string) error {
	f.wishlist = slices.DeleteFunc(f.wishlist, func(p string) bool { return p == productID })
	return nil
}

func (f *fakeStore) Wishlist(context.Context, string) ([]string, error) {
	return slices.Clone(f.wishlist), nil
}

func (f *fakeCatalog) ProductExists(_ context.Context, id string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.products[id], nil
}

type fakeCatalog struct {
	quotes   map[string]model.Quote
	products map[string]bool
	err      error
	asked    [][]string
	// failAfter > 0: the calls after that many succeed fail with ErrUnavailable.
	failAfter int
}

func (f *fakeCatalog) Quote(_ context.Context, ids []string) (map[string]model.Quote, error) {
	f.asked = append(f.asked, ids)
	if f.failAfter > 0 && len(f.asked) > f.failAfter {
		return nil, model.ErrUnavailable
	}
	if f.err != nil {
		return nil, f.err
	}
	out := map[string]model.Quote{}
	for _, id := range ids {
		if q, ok := f.quotes[id]; ok {
			out[id] = q
		}
	}
	return out, nil
}

func fixture(lines ...model.Line) (*service.Cart, *fakeStore, *fakeCatalog) {
	store := &fakeStore{lines: lines}
	cat := &fakeCatalog{quotes: map[string]model.Quote{
		sku:  {Price: 150_000, Available: 10, Buyable: true},
		sku2: {Price: 80_000, Available: 5, Buyable: true},
	}, products: map[string]bool{product: true}}
	return service.New(store, cat), store, cat
}

func TestPutRefusalsLeaveTheCartUntouched(t *testing.T) {
	full := make([]model.Line, model.MaxLines)
	for i := range full {
		full[i] = model.Line{SkuID: fmt.Sprintf("00000000-0000-7000-8000-%012d", i+100), Qty: 1, UnitPriceSeen: 1}
	}
	for _, tc := range []struct {
		name   string
		lines  []model.Line
		quote  model.Quote
		qty    int32
		price  int64
		add    bool
		want   model.Refusal
		avail  int32
		actual int64
	}{
		{"not for sale", nil, model.Quote{Price: 150_000, Available: 10}, 1, 150_000, true, model.RefusalSkuUnavailable, 0, 0},
		{"the price moved", nil, model.Quote{Price: 160_000, Available: 10, Buyable: true}, 1, 150_000, true, model.RefusalPriceChanged, 0, 160_000},
		{"more than there is", []model.Line{{SkuID: sku, Qty: 8, UnitPriceSeen: 150_000}}, model.Quote{Price: 150_000, Available: 10, Buyable: true}, 3, 150_000, true, model.RefusalOutOfStock, 10, 0},
		{"set above the stock", nil, model.Quote{Price: 150_000, Available: 2, Buyable: true}, 3, 150_000, false, model.RefusalOutOfStock, 2, 0},
		{"a 51st line", full, model.Quote{Price: 150_000, Available: 10, Buyable: true}, 1, 150_000, true, model.RefusalLimitReached, 0, 0},
		{"the price is checked before the stock", nil, model.Quote{Price: 160_000, Available: 0, Buyable: true}, 1, 150_000, true, model.RefusalPriceChanged, 0, 160_000},
		{"cannot pass 99 even when stock is capped there", []model.Line{{SkuID: sku, Qty: 90, UnitPriceSeen: 150_000}}, model.Quote{Price: 150_000, Available: 99, Buyable: true}, 10, 150_000, true, model.RefusalOutOfStock, 99, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, store, cat := fixture(tc.lines...)
			cat.quotes[sku] = tc.quote
			before := slices.Clone(store.lines)
			put := svc.SetItemQty
			if tc.add {
				put = svc.AddItem
			}
			ch, err := put(context.Background(), user, sku, tc.qty, tc.price)
			if err != nil {
				t.Fatal(err)
			}
			if ch.Refusal != tc.want || ch.Available != tc.avail || ch.Price != tc.actual {
				t.Errorf("change = %+v, want refusal %v available %d price %d", ch, tc.want, tc.avail, tc.actual)
			}
			if !slices.Equal(store.lines, before) {
				t.Errorf("a refused change wrote: %v → %v", before, store.lines)
			}
			if len(ch.Lines) != len(before) {
				t.Errorf("a refusal answers with the cart as it stands: %d lines, want %d", len(ch.Lines), len(before))
			}
		})
	}
}

func TestPutWritesTheQuotedPrice(t *testing.T) {
	svc, store, _ := fixture(model.Line{SkuID: sku, Qty: 2, UnitPriceSeen: 140_000})
	ch, err := svc.AddItem(context.Background(), user, sku, 3, 150_000)
	if err != nil || ch.Refusal != model.RefusalNone {
		t.Fatalf("AddItem = %+v, %v", ch, err)
	}
	if want := []model.Line{{SkuID: sku, Qty: 5, UnitPriceSeen: 150_000}}; !slices.Equal(store.lines, want) {
		t.Errorf("lines = %v, want %v: add sums the quantities and records the price accepted now", store.lines, want)
	}
	ch, err = svc.SetItemQty(context.Background(), user, sku, 1, 150_000)
	if err != nil || ch.Refusal != model.RefusalNone || store.lines[0].Qty != 1 {
		t.Errorf("SetItemQty = %+v, %v, lines %v; want qty 1", ch, err, store.lines)
	}
	if len(ch.Lines) != 1 || ch.Lines[0].Price != 150_000 || ch.Lines[0].Available != 10 || !ch.Lines[0].Buyable {
		t.Errorf("the answer carries the cart with catalog's view: %+v", ch.Lines)
	}
}

func TestLoweringAQuantityIsAllowedWhenStockFellBelowIt(t *testing.T) {
	svc, store, cat := fixture(model.Line{SkuID: sku, Qty: 5, UnitPriceSeen: 150_000})
	cat.quotes[sku] = model.Quote{Price: 150_000, Available: 2, Buyable: true}
	if ch, err := svc.SetItemQty(context.Background(), user, sku, 3, 150_000); err != nil || ch.Refusal != model.RefusalNone || store.lines[0].Qty != 3 {
		t.Errorf("5 → 3 with 2 in stock: %+v, %v, lines %v; want it done", ch, err, store.lines)
	}
}

func TestAnExistingLineIsNotBlockedByTheLineLimit(t *testing.T) {
	full := make([]model.Line, model.MaxLines)
	full[0] = model.Line{SkuID: sku, Qty: 1, UnitPriceSeen: 150_000}
	for i := 1; i < len(full); i++ {
		full[i] = model.Line{SkuID: "x", Qty: 1, UnitPriceSeen: 1}
	}
	svc, _, _ := fixture(full...)
	if ch, err := svc.AddItem(context.Background(), user, sku, 1, 150_000); err != nil || ch.Refusal != model.RefusalNone {
		t.Errorf("adding to a line of a full cart: %+v, %v", ch, err)
	}
}

func TestPutRejectsWhatIsNotAnAnswerableRequest(t *testing.T) {
	svc, store, cat := fixture()
	for name, call := range map[string]func() error{
		"a bad sku id":      func() error { _, err := svc.AddItem(context.Background(), user, "nope", 1, 150_000); return err },
		"quantity 0":        func() error { _, err := svc.AddItem(context.Background(), user, sku, 0, 150_000); return err },
		"quantity 100":      func() error { _, err := svc.SetItemQty(context.Background(), user, sku, 100, 150_000); return err },
		"no expected price": func() error { _, err := svc.AddItem(context.Background(), user, sku, 1, 0); return err },
		"remove a bad id":   func() error { _, err := svc.RemoveItem(context.Background(), user, "nope"); return err },
		"remove, empty id":  func() error { _, err := svc.RemoveItem(context.Background(), user, ""); return err },
		"set, a bad sku id": func() error { _, err := svc.SetItemQty(context.Background(), user, "", 1, 150_000); return err },
		"negative price":    func() error { _, err := svc.SetItemQty(context.Background(), user, sku, 1, -5); return err },
		"negative quantity": func() error { _, err := svc.AddItem(context.Background(), user, sku, -1, 150_000); return err },
	} {
		if err := call(); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v, want ErrInvalidArgument", name, err)
		}
	}
	if len(cat.asked) != 0 || len(store.lines) != 0 {
		t.Errorf("a malformed request reached catalog (%v) or the store (%v)", cat.asked, store.lines)
	}
}

func TestASkuIdInAnotherSpellingIsTheSameSku(t *testing.T) {
	svc, store, _ := fixture()
	upper := "00000000-0000-7000-8000-0000000000A1" // catalog answers in lower case
	if ch, err := svc.AddItem(context.Background(), user, upper, 1, 150_000); err != nil || ch.Refusal != model.RefusalNone || len(store.lines) != 1 || store.lines[0].SkuID != sku {
		t.Errorf("AddItem = %+v, %v, lines %v; want the line stored under %s", ch, err, store.lines, sku)
	}
	if _, err := svc.RemoveItem(context.Background(), user, upper); err != nil || len(store.lines) != 0 {
		t.Errorf("RemoveItem: %v, lines %v; want it removed", err, store.lines)
	}
}

// A change is committed before the cart is read back: catalog failing then must not fail the call.
func TestACatalogFailureAfterTheWriteStillAnswersWithTheCart(t *testing.T) {
	svc, store, cat := fixture()
	cat.failAfter = 1 // the pre-check passes, the read-back fails
	ch, err := svc.AddItem(context.Background(), user, sku, 1, 150_000)
	if err != nil || ch.Refusal != model.RefusalNone {
		t.Fatalf("AddItem = %+v, %v; want success", ch, err)
	}
	if len(store.lines) != 1 || len(ch.Lines) != 1 || ch.Lines[0].SkuID != sku || ch.Lines[0].Qty != 1 || ch.Lines[0].Price != 0 {
		t.Errorf("stored %v, answered %+v; want the stored line, unpriced", store.lines, ch.Lines)
	}
}

func TestAnUnknownSkuIsNotFound(t *testing.T) {
	svc, _, cat := fixture()
	delete(cat.quotes, sku)
	if _, err := svc.AddItem(context.Background(), user, sku, 1, 150_000); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestACatalogFailureChangesNothingAndIsReported(t *testing.T) {
	svc, store, cat := fixture()
	cat.err = model.ErrUnavailable
	if _, err := svc.AddItem(context.Background(), user, sku, 1, 150_000); !errors.Is(err, model.ErrUnavailable) {
		t.Errorf("AddItem err = %v, want ErrUnavailable", err)
	}
	if _, err := svc.Get(context.Background(), user); !errors.Is(err, model.ErrUnavailable) {
		t.Errorf("Get err = %v, want ErrUnavailable", err)
	}
	if len(store.lines) != 0 {
		t.Errorf("lines = %v after a failed call", store.lines)
	}
}

func TestRemoveDropsTheLineAndANonexistentLineIsNotAnError(t *testing.T) {
	svc, store, _ := fixture(model.Line{SkuID: sku, Qty: 2, UnitPriceSeen: 150_000}, model.Line{SkuID: sku2, Qty: 1, UnitPriceSeen: 80_000})
	for range 2 { // the second call finds nothing to remove and is not an error
		ch, err := svc.RemoveItem(context.Background(), user, sku)
		if err != nil || ch.Refusal != model.RefusalNone {
			t.Fatalf("RemoveItem = %+v, %v", ch, err)
		}
		if len(ch.Lines) != 1 || ch.Lines[0].SkuID != sku2 || len(store.lines) != 1 {
			t.Errorf("lines after remove = %+v, stored %v", ch.Lines, store.lines)
		}
	}
}

func TestGetShowsASkuCatalogForgotAsUnbuyableWithoutAPrice(t *testing.T) {
	svc, _, cat := fixture(model.Line{SkuID: sku, Qty: 2, UnitPriceSeen: 150_000}, model.Line{SkuID: sku2, Qty: 1, UnitPriceSeen: 80_000})
	delete(cat.quotes, sku2)
	lines, err := svc.Get(context.Background(), user)
	if err != nil || len(lines) != 2 {
		t.Fatalf("Get = %v, %v", lines, err)
	}
	if !lines[0].Buyable || lines[0].Price != 150_000 {
		t.Errorf("known line = %+v", lines[0])
	}
	if lines[1].Buyable || lines[1].Price != 0 || lines[1].UnitPriceSeen != 80_000 || lines[1].Qty != 1 {
		t.Errorf("forgotten line = %+v, want stored fields kept and no price", lines[1])
	}
	if len(cat.asked) != 1 || len(cat.asked[0]) != 2 {
		t.Errorf("catalog was asked %v, want one call for both SKUs", cat.asked)
	}
}
