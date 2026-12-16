package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

// spyAdmin records what reached the repository.
type spyAdmin struct {
	service.AdminRepository // nil: only the writes below are called
	create                  *model.NewProduct
	update                  *model.ProductFields
	updateID                string
	sku                     *model.NewSku
	receipt                 []model.ReceiptLine
	calls                   int
	price                   model.PriceChange
}

func (s *spyAdmin) CreateProduct(_ context.Context, _ uuid.UUID, p model.NewProduct) (model.AdminProduct, error) {
	s.calls++
	s.create = &p
	return model.AdminProduct{}, nil
}

func (s *spyAdmin) UpdateProduct(_ context.Context, _ uuid.UUID, id string, _ int32, f model.ProductFields, _ map[model.Locale]model.TranslationInput) (model.AdminProduct, error) {
	s.calls++
	s.update, s.updateID = &f, id
	return model.AdminProduct{}, nil
}

func (s *spyAdmin) AddSku(_ context.Context, _ uuid.UUID, _ string, _ int32, k model.NewSku) (model.AdminProduct, error) {
	s.calls++
	s.sku = &k
	return model.AdminProduct{}, nil
}

func (s *spyAdmin) UpdateSku(context.Context, uuid.UUID, string, string, int32, model.SkuPatch) (model.AdminProduct, error) {
	s.calls++
	return model.AdminProduct{}, nil
}

func (s *spyAdmin) SetProductStatus(context.Context, uuid.UUID, string, int32, model.ProductStatus) (model.AdminProduct, error) {
	s.calls++
	return model.AdminProduct{}, nil
}

func (s *spyAdmin) AddOptionValue(context.Context, uuid.UUID, string, string, int32, map[model.Locale]string) (model.AdminProduct, error) {
	s.calls++
	return model.AdminProduct{}, nil
}

func ptr[T any](v T) *T { return &v }

func validProduct() model.NewProduct {
	return model.NewProduct{
		Fields:       model.ProductFields{BrandID: ptr(uuid.NewString()), CategoryID: ptr(strings.ToUpper(uuid.NewString()))},
		Translations: map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("  Formula  ")}},
		Price:        1000, WeightGrams: 100, CodePrefix: "F-1",
	}
}

func labels(en string) map[model.Locale]string { return map[model.Locale]string{model.LocaleEN: en} }

func TestAdminCreateIsValidatedAndDefaulted(t *testing.T) {
	ctx, actor := context.Background(), uuid.New()
	spy := &spyAdmin{}
	svc := service.NewAdmin(spy, model.DefaultTunables)
	if _, err := svc.CreateProduct(ctx, actor, validProduct()); err != nil {
		t.Fatal(err)
	}
	f, tr := spy.create.Fields, spy.create.Translations[model.LocaleEN]
	if *f.Audience != "BABY" || *f.AgeMin != 0 || *f.AgeMax != model.UnboundedAge || string(f.Attributes) != "{}" || *tr.Name != "Formula" || *f.CategoryID != strings.ToLower(*f.CategoryID) {
		t.Errorf("defaults and normalisation: %+v %+v", f, tr)
	}

	axes := 0
	axis := func(n int) model.OptionInput {
		axes++
		o := model.OptionInput{Names: labels(fmt.Sprint("Axis", axes))}
		for i := range n {
			o.Values = append(o.Values, labels(fmt.Sprint("v", i)))
		}
		return o
	}
	long := strings.Repeat("x", 201)
	for name, mod := range map[string]func(*model.NewProduct){
		"no brand":              func(p *model.NewProduct) { p.Fields.BrandID = nil },
		"brand not a uuid":      func(p *model.NewProduct) { p.Fields.BrandID = ptr("x") },
		"no category":           func(p *model.NewProduct) { p.Fields.CategoryID = nil },
		"unknown audience":      func(p *model.NewProduct) { p.Fields.Audience = ptr("DOG") },
		"age range reversed":    func(p *model.NewProduct) { p.Fields.AgeMin, p.Fields.AgeMax = ptr(int32(12)), ptr(int32(6)) },
		"age above the maximum": func(p *model.NewProduct) { p.Fields.AgeMax = ptr(int32(40000)) },
		"attributes too big":    func(p *model.NewProduct) { p.Fields.Attributes = []byte(`{"a":"` + strings.Repeat("x", 17<<10) + `"}`) },
		"no english": func(p *model.NewProduct) {
			p.Translations = map[model.Locale]model.TranslationInput{model.LocaleVI: {Name: ptr("x")}}
		},
		"english without name": func(p *model.NewProduct) { p.Translations[model.LocaleEN] = model.TranslationInput{} },
		"blank name":           func(p *model.NewProduct) { p.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("   ")} },
		"name too long":        func(p *model.NewProduct) { p.Translations[model.LocaleEN] = model.TranslationInput{Name: &long} },
		"unknown locale":       func(p *model.NewProduct) { p.Translations["fr"] = model.TranslationInput{Name: ptr("x")} },
		"bad slug": func(p *model.NewProduct) {
			p.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("x"), Slug: ptr("Bad Slug")}
		},
		"description too long": func(p *model.NewProduct) {
			p.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("x"), Description: ptr(strings.Repeat("d", 20001))}
		},
		"price too high":       func(p *model.NewProduct) { p.Price = 10_000_000_001 },
		"weight too high":      func(p *model.NewProduct) { p.WeightGrams = 10_000_001 },
		"duplicate axis names": func(p *model.NewProduct) { a := axis(1); p.Options = []model.OptionInput{a, a} },
		"duplicate value labels": func(p *model.NewProduct) {
			p.Options = []model.OptionInput{{Names: labels("Size"), Values: []map[model.Locale]string{labels("A"), labels("a")}}}
		},
		"no price":              func(p *model.NewProduct) { p.Price = 0 },
		"no weight":             func(p *model.NewProduct) { p.WeightGrams = 0 },
		"bad prefix":            func(p *model.NewProduct) { p.CodePrefix = "bad prefix" },
		"four axes":             func(p *model.NewProduct) { p.Options = []model.OptionInput{axis(1), axis(1), axis(1), axis(1)} },
		"an axis with no value": func(p *model.NewProduct) { p.Options = []model.OptionInput{axis(0)} },
		"21 values":             func(p *model.NewProduct) { p.Options = []model.OptionInput{axis(21)} },
		"101 combinations":      func(p *model.NewProduct) { p.Options = []model.OptionInput{axis(20), axis(6)} },
		"axis name without en": func(p *model.NewProduct) {
			p.Options = []model.OptionInput{{Names: map[model.Locale]string{model.LocaleVI: "x"}, Values: []map[model.Locale]string{labels("a")}}}
		},
		"value without en": func(p *model.NewProduct) {
			p.Options = []model.OptionInput{{Names: labels("Size"), Values: []map[model.Locale]string{{model.LocaleVI: "a"}}}}
		},
	} {
		spy.calls = 0
		p := validProduct()
		mod(&p)
		if _, err := svc.CreateProduct(ctx, actor, p); !errors.Is(err, model.ErrInvalidArgument) || spy.calls != 0 {
			t.Errorf("%s: %v (repository called %d times), want ErrInvalidArgument and no call", name, err, spy.calls)
		}
	}
	p := validProduct()
	p.Options = []model.OptionInput{axis(20), axis(5)} // exactly 100
	if _, err := svc.CreateProduct(ctx, actor, p); err != nil {
		t.Errorf("100 combinations: %v", err)
	}
}

func (s *spyAdmin) SetSkuPrice(_ context.Context, _ uuid.UUID, _, _ string, _ int32, p model.PriceChange) (model.AdminProduct, error) {
	s.calls++
	s.price = p
	return model.AdminProduct{}, nil
}

func (s *spyAdmin) PendingPrices(context.Context) ([]model.PendingPrice, error) { return nil, nil }

func (s *spyAdmin) ApprovePrice(context.Context, uuid.UUID, string) (model.AdminProduct, error) {
	s.calls++
	return model.AdminProduct{}, nil
}

func (s *spyAdmin) RejectPrice(context.Context, uuid.UUID, string) error { s.calls++; return nil }

func (s *spyAdmin) CreatePriceSchedule(context.Context, uuid.UUID, string, string, int32, model.Campaign) (model.AdminProduct, error) {
	s.calls++
	return model.AdminProduct{}, nil
}

func (s *spyAdmin) EndPriceSchedule(context.Context, uuid.UUID, string, string, string, int32) (model.AdminProduct, error) {
	s.calls++
	return model.AdminProduct{}, nil
}

func (s *spyAdmin) CreateBundle(context.Context, uuid.UUID, string, int32, model.NewBundle) (model.AdminProduct, error) {
	s.calls++
	return model.AdminProduct{}, nil
}

func TestAdminPriceScheduleAndBundleWritesAreValidated(t *testing.T) {
	ctx, actor, id := context.Background(), uuid.New(), uuid.NewString()
	other := uuid.NewString()
	spy := &spyAdmin{}
	svc := service.NewAdmin(spy, model.DefaultTunables)
	soon, day := time.Now().Add(time.Hour), 24*time.Hour
	camp := model.Campaign{Price: 50, Start: soon, End: soon.Add(day)}
	for name, p := range map[string]model.PriceChange{
		"zero": {Price: 0}, "too high": {Price: 10_000_000_001}, "compare not above": {Price: 100, CompareAt: 100}, "negative compare": {Price: 100, CompareAt: -1},
	} {
		if _, err := svc.SetSkuPrice(ctx, actor, id, other, 0, p); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("price %s: %v", name, err)
		}
	}
	if _, err := svc.SetSkuPrice(ctx, actor, id, other, -1, model.PriceChange{Price: 1}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("negative version: %v", err)
	}
	for name, c := range map[string]model.Campaign{
		"zero price": {Start: soon, End: soon.Add(day)}, "in the past": {Price: 50, Start: time.Now().Add(-time.Hour), End: soon},
		"ends before it starts": {Price: 50, Start: soon, End: soon.Add(-time.Minute)}, "over 90 days": {Price: 50, Start: soon, End: soon.Add(91 * day)},
	} {
		if _, err := svc.CreatePriceSchedule(ctx, actor, id, other, 0, c); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("schedule %s: %v", name, err)
		}
	}
	if _, err := svc.EndPriceSchedule(ctx, actor, id, other, "x", 0); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("end schedule bad id: %v", err)
	}
	bundle := model.NewBundle{Code: "C-1", Price: 100, WeightGrams: 10, Components: []model.BundleComponent{{SkuID: id, Qty: 1}, {SkuID: other, Qty: 2}}}
	for name, mod := range map[string]func(*model.NewBundle){
		"code":         func(b *model.NewBundle) { b.Code = "-x" },
		"price":        func(b *model.NewBundle) { b.Price = 0 },
		"weight":       func(b *model.NewBundle) { b.WeightGrams = 0 },
		"one part":     func(b *model.NewBundle) { b.Components = b.Components[:1] },
		"eleven parts": func(b *model.NewBundle) { b.Components = slices.Repeat(b.Components[:1], 11) },
		"same twice": func(b *model.NewBundle) {
			b.Components = []model.BundleComponent{{SkuID: id, Qty: 1}, {SkuID: strings.ToUpper(id), Qty: 1}}
		},
		"qty zero": func(b *model.NewBundle) {
			b.Components = []model.BundleComponent{{SkuID: id, Qty: 0}, {SkuID: other, Qty: 1}}
		},
		"qty 100": func(b *model.NewBundle) {
			b.Components = []model.BundleComponent{{SkuID: id, Qty: 100}, {SkuID: other, Qty: 1}}
		},
		"bad sku id": func(b *model.NewBundle) {
			b.Components = []model.BundleComponent{{SkuID: "x", Qty: 1}, {SkuID: other, Qty: 1}}
		},
	} {
		b := bundle
		mod(&b)
		if _, err := svc.CreateBundle(ctx, actor, id, 0, b); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("bundle %s: %v", name, err)
		}
	}
	if spy.calls != 0 {
		t.Errorf("%d invalid writes reached the repository", spy.calls)
	}
	if _, err := svc.SetSkuPrice(ctx, actor, id, other, 0, model.PriceChange{Price: 100, CompareAt: 150}); err != nil {
		t.Errorf("valid price: %v", err)
	}
	if _, err := svc.CreatePriceSchedule(ctx, actor, id, other, 0, camp); err != nil {
		t.Errorf("valid schedule: %v", err)
	}
	if _, err := svc.CreateBundle(ctx, actor, id, 0, bundle); err != nil {
		t.Errorf("valid bundle: %v", err)
	}
}

func (s *spyAdmin) GetProductStock(context.Context, string) ([]model.SkuStock, error) {
	s.calls++
	return nil, nil
}

func (s *spyAdmin) ReceiveStock(_ context.Context, _ uuid.UUID, _, _ string, l []model.ReceiptLine) ([]model.SkuStock, error) {
	s.calls++
	s.receipt = l
	return nil, nil
}

func (s *spyAdmin) AdjustStock(context.Context, uuid.UUID, string, string, []model.StockCount) ([]model.SkuStock, error) {
	s.calls++
	return nil, nil
}

func TestAdminStockWritesAreValidated(t *testing.T) {
	ctx, actor, id, other := context.Background(), uuid.New(), uuid.NewString(), uuid.NewString()
	spy := &spyAdmin{}
	svc := service.NewAdmin(spy, model.DefaultTunables)
	day := func(n int) string {
		return time.Now().In(time.FixedZone("ICT", 7*3600)).AddDate(0, 0, n).Format("2006-01-02")
	}
	line := model.ReceiptLine{SkuID: id, LotCode: "L-1", ExpiresOn: day(30), Qty: 5}
	for name, mod := range map[string]func(*model.ReceiptLine){
		"sku id": func(l *model.ReceiptLine) { l.SkuID = "x" }, "lot code": func(l *model.ReceiptLine) { l.LotCode = "-x" }, "long lot code": func(l *model.ReceiptLine) { l.LotCode = strings.Repeat("a", 41) },
		"qty zero": func(l *model.ReceiptLine) { l.Qty = 0 }, "qty over": func(l *model.ReceiptLine) { l.Qty = 100_001 },
		"expired": func(l *model.ReceiptLine) { l.ExpiresOn = day(-1) }, "expires today": func(l *model.ReceiptLine) { l.ExpiresOn = day(0) },
		"not a date": func(l *model.ReceiptLine) { l.ExpiresOn = "2030-1-5" }, "far future": func(l *model.ReceiptLine) { l.ExpiresOn = day(366 * 21) },
	} {
		l := line
		mod(&l)
		if _, err := svc.ReceiveStock(ctx, actor, id, "", []model.ReceiptLine{l}); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("receipt %s: %v", name, err)
		}
	}
	for name, tc := range map[string]struct {
		id, note string
		lines    []model.ReceiptLine
	}{
		"receipt id": {"x", "", []model.ReceiptLine{line}}, "note": {id, strings.Repeat("n", 501), []model.ReceiptLine{line}}, "no lines": {id, "", nil},
		"101 lines": {id, "", slices.Repeat([]model.ReceiptLine{line}, 101)}, "the same lot twice": {id, "", []model.ReceiptLine{line, line}},
	} {
		if _, err := svc.ReceiveStock(ctx, actor, tc.id, tc.note, tc.lines); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("receipt %s: %v", name, err)
		}
	}
	count := model.StockCount{LotID: id, Counted: 1, Expected: 2}
	for name, c := range map[string]model.StockCount{
		"lot id": {LotID: "x"}, "negative counted": {LotID: id, Counted: -1}, "negative expected": {LotID: id, Expected: -1}, "counted over": {LotID: id, Counted: 10_000_001},
	} {
		if _, err := svc.AdjustStock(ctx, actor, id, "", []model.StockCount{c}); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("count %s: %v", name, err)
		}
	}
	if _, err := svc.AdjustStock(ctx, actor, id, "", []model.StockCount{count, count}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a lot twice: %v", err)
	}
	if _, err := svc.AdjustStock(ctx, actor, "x", "", []model.StockCount{count}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("adjustment id: %v", err)
	}
	if _, err := svc.GetProductStock(ctx, "x"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("product id: %v", err)
	}
	if spy.calls != 0 {
		t.Errorf("%d invalid writes reached the repository", spy.calls)
	}
	// Lines reach the repository with lower-cased ids, sorted by (SKU, lot) so concurrent receipts lock lots in one order.
	a, b := other, id
	if a > b { // compared lower-case, as the service sorts; keep the pair out of order whichever way the random ids fall
		a, b = b, a
	}
	if _, err := svc.ReceiveStock(ctx, actor, id, " note ", []model.ReceiptLine{{SkuID: strings.ToUpper(b), LotCode: "B", Qty: 1}, {SkuID: strings.ToUpper(a), LotCode: "A", Qty: 1}}); err != nil {
		t.Fatal(err)
	}
	if len(spy.receipt) != 2 || spy.receipt[0].SkuID != strings.ToLower(a) || spy.receipt[1].SkuID != strings.ToLower(b) {
		t.Errorf("lines %+v", spy.receipt)
	}
	if _, err := svc.AdjustStock(ctx, actor, id, "", []model.StockCount{count}); err != nil {
		t.Errorf("valid count: %v", err)
	}
}

func TestAdminWritesAreValidated(t *testing.T) {
	ctx, actor, id := context.Background(), uuid.New(), uuid.NewString()
	spy := &spyAdmin{}
	svc := service.NewAdmin(spy, model.DefaultTunables)
	sku := model.NewSku{Code: "A-1", Price: 100, WeightGrams: 10}
	fail := map[string]error{}
	rec := func(name string, err error) { fail[name] = err }
	_, err := svc.UpdateProduct(ctx, actor, "not-a-uuid", 0, model.ProductFields{}, nil)
	rec("update bad id", err)
	_, err = svc.UpdateProduct(ctx, actor, id, -1, model.ProductFields{}, nil)
	rec("update negative version", err)
	_, err = svc.UpdateProduct(ctx, actor, id, 0, model.ProductFields{}, map[model.Locale]model.TranslationInput{model.LocaleVI: {Slug: ptr("-bad-")}})
	rec("update bad slug", err)
	_, err = svc.SetProductStatus(ctx, actor, id, 0, "DELETED")
	rec("status unknown", err)
	_, err = svc.AddOptionValue(ctx, actor, id, "x", 0, labels("a"))
	rec("value bad option id", err)
	_, err = svc.AddOptionValue(ctx, actor, id, uuid.NewString(), 0, map[model.Locale]string{model.LocaleVI: "a"})
	rec("value without en", err)
	for name, mod := range map[string]func(*model.NewSku){
		"code":                func(s *model.NewSku) { s.Code = "-x" },
		"barcode":             func(s *model.NewSku) { s.Barcode = "12ab" },
		"price":               func(s *model.NewSku) { s.Price = 0 },
		"weight":              func(s *model.NewSku) { s.WeightGrams = 0 },
		"compare at not more": func(s *model.NewSku) { s.CompareAt = 100 },
		"value id":            func(s *model.NewSku) { s.ValueIDs = []string{"x"} },
		"four values":         func(s *model.NewSku) { s.ValueIDs = []string{id, id, id, id} },
		"price too high":      func(s *model.NewSku) { s.Price = 10_000_000_001 },
		"weight too high":     func(s *model.NewSku) { s.WeightGrams = 10_000_001 },
		"compare at too high": func(s *model.NewSku) { s.CompareAt = 10_000_000_001 },
	} {
		s := sku
		mod(&s)
		_, err := svc.AddSku(ctx, actor, id, 0, s)
		rec("add sku "+name, err)
	}
	for name, p := range map[string]model.SkuPatch{
		"code": {Code: ptr("")}, "barcode": {Barcode: ptr("1")}, "compare at": {CompareAt: ptr(int64(-1))}, "weight": {WeightGrams: ptr(int32(0))},
		"weight high": {WeightGrams: ptr(int32(10_000_001))}, "compare at high": {CompareAt: ptr(int64(10_000_000_001))},
	} {
		_, err := svc.UpdateSku(ctx, actor, id, uuid.NewString(), 0, p)
		rec("update sku "+name, err)
	}
	for name, err := range fail {
		if !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v, want ErrInvalidArgument", name, err)
		}
	}
	if spy.calls != 0 {
		t.Errorf("%d invalid writes reached the repository", spy.calls)
	}
	// An id is handed on lower-cased; a barcode may be empty and a clear (0, "") passes.
	if _, err := svc.UpdateProduct(ctx, actor, strings.ToUpper(id), 3, model.ProductFields{}, nil); err != nil || spy.updateID != id {
		t.Errorf("update: %v, id %q", err, spy.updateID)
	}
	if _, err := svc.UpdateSku(ctx, actor, id, uuid.NewString(), 0, model.SkuPatch{Barcode: ptr(""), CompareAt: ptr(int64(0))}); err != nil {
		t.Errorf("clearing a barcode and a compare-at price: %v", err)
	}
	if _, err := svc.AddSku(ctx, actor, id, 0, model.NewSku{ValueIDs: []string{strings.ToUpper(id)}, Code: "A", Barcode: "12345678", Price: 5, CompareAt: 6, WeightGrams: 1}); err != nil || spy.sku.ValueIDs[0] != id {
		t.Errorf("add sku: %v %+v", err, spy.sku)
	}
}

// The rise guard is the tunable's at every call, the default (50) without one, and a caller cannot set it.
func TestAdminPriceRiseGuardFollowsTheTunables(t *testing.T) {
	ctx, actor, id, sku := context.Background(), uuid.New(), uuid.NewString(), uuid.NewString()
	spy, tun := &spyAdmin{}, model.DefaultTunables()
	svc := service.NewAdmin(spy, func() model.Tunables { return tun })
	if _, err := svc.SetSkuPrice(ctx, actor, id, sku, 0, model.PriceChange{Price: 100, MaxRisePct: 900}); err != nil || spy.price.MaxRisePct != 50 {
		t.Fatalf("default: %v, %d", err, spy.price.MaxRisePct)
	}
	tun.MaxPriceRisePct = 20
	if _, err := svc.SetSkuPrice(ctx, actor, id, sku, 0, model.PriceChange{Price: 100}); err != nil || spy.price.MaxRisePct != 20 {
		t.Fatalf("tuned: %v, %d", err, spy.price.MaxRisePct)
	}
}
