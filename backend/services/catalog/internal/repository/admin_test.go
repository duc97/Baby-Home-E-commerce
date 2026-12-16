package repository_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

// lockProductSlugs is repository's (unexported) key of the slug lock.
const lockProductSlugs = 2026102003

func ptr[T any](v T) *T { return &v }

// recorder stands in for the cache: it notes what each commit asked to forget.
type recorder struct {
	mu          sync.Mutex
	ids, slugs  []string
	invalidated int
}

func (r *recorder) Invalidate(_ context.Context, ids []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ids, r.invalidated = append(r.ids, ids...), r.invalidated+1
}

func (r *recorder) InvalidateSlugs(_ context.Context, slugs []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.slugs = append(r.slugs, slugs...)
}

func (r *recorder) reset() { r.mu.Lock(); r.ids, r.slugs, r.invalidated = nil, nil, 0; r.mu.Unlock() }

type admFx struct {
	*invFx
	brand, cat, child string
	rec               *recorder
	svc               *service.Admin
	actor             uuid.UUID
}

// newAdmFx is a Postgres with catalog's schema, the runtime role catalog_app (which cannot change the audit log), and the admin writes on it.
func newAdmFx(t *testing.T) *admFx {
	t.Helper()
	f := &admFx{invFx: newInvFx(t), rec: &recorder{}, actor: uuid.New()}
	f.exec(`REVOKE UPDATE, DELETE ON admin_audit_log FROM catalog_app`)
	if err := f.admin.QueryRow(context.Background(), `SELECT brand_id, category_id FROM products WHERE id = $1`, f.product).Scan(&f.brand, &f.cat); err != nil {
		t.Fatal(err)
	}
	f.child = uuid.NewString()
	f.exec(`INSERT INTO categories (id, parent_id, path) VALUES ($1, $2, ARRAY[$2, $1]::uuid[])`, f.child, f.cat)
	f.svc = service.NewAdmin(repository.NewAdmin(f.appPool(""), f.rec), model.DefaultTunables)
	return f
}

func (f *admFx) newProduct() model.NewProduct {
	return model.NewProduct{
		Fields:       model.ProductFields{BrandID: &f.brand, CategoryID: &f.cat},
		Translations: map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Organic formula")}},
		Price:        100000, WeightGrams: 800, CodePrefix: "F",
	}
}

func opt(en, vi string, values ...string) model.OptionInput {
	o := model.OptionInput{Names: map[model.Locale]string{model.LocaleEN: en, model.LocaleVI: vi}}
	for _, v := range values {
		o.Values = append(o.Values, map[model.Locale]string{model.LocaleEN: v, model.LocaleVI: "vi " + v})
	}
	return o
}

func (f *admFx) create(mod ...func(*model.NewProduct)) model.AdminProduct {
	f.t.Helper()
	p := f.newProduct()
	for _, m := range mod {
		m(&p)
	}
	got, err := f.svc.CreateProduct(context.Background(), f.actor, p)
	if err != nil {
		f.t.Fatalf("CreateProduct: %v", err)
	}
	return got
}

func (f *admFx) str(sql string, args ...any) (s string) {
	f.t.Helper()
	if err := f.admin.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func is(t *testing.T, what string, err error, want *model.Reason) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: %v, want %s", what, err, want.Code)
	}
}

func (f *admFx) skuByCode(p model.AdminProduct, code string) model.AdminSku {
	f.t.Helper()
	for _, s := range p.Skus {
		if s.Code == code {
			return s
		}
	}
	f.t.Fatalf("no SKU %s in %+v", code, p.Skus)
	return model.AdminSku{}
}

func TestAdminCreateGeneratesEverySkuCombination(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	got := f.create(func(p *model.NewProduct) {
		p.Fields.CategoryID = &f.child
		p.Translations[model.LocaleVI] = model.TranslationInput{Name: ptr("Sữa Công Thức Đặc Biệt"), Description: ptr("mô tả")}
		p.Options = []model.OptionInput{opt("Size", "Dung tích", "400g", "800g"), opt("Flavour", "Vị", "plain", "vanilla", "choc")}
	})
	if got.Version != 0 || got.Status != model.ProductDraft || got.ListingPrice != 0 || len(got.Skus) != 6 || len(got.Options) != 2 {
		t.Fatalf("created %+v", got)
	}
	if got.Translations[model.LocaleVI].Slug != "sua-cong-thuc-dac-biet" || got.Translations[model.LocaleEN].Slug != "organic-formula" || got.Translations[model.LocaleVI].Description != "mô tả" {
		t.Errorf("slugs are not made from the names: %+v", got.Translations)
	}
	// category_path comes from the category, not from the caller.
	if path := f.str(`SELECT category_path::text FROM products WHERE id = $1`, got.ID); path != "{"+f.cat+","+f.child+"}" {
		t.Errorf("category_path = %s", path)
	}
	want := map[string]string{"F-1-1": "400g / plain", "F-1-3": "400g / choc", "F-2-2": "800g / vanilla"}
	for code, label := range want {
		s := f.skuByCode(got, code)
		if s.Labels[model.LocaleEN] != label || s.Price != 100000 || s.WeightGrams != 800 || !s.Active || len(s.ValueIDs) != 2 {
			t.Errorf("%s = %+v, want label %q", code, s, label)
		}
	}
	if s := f.skuByCode(got, "F-2-2"); s.Labels[model.LocaleVI] != "vi 800g / vi vanilla" {
		t.Errorf("vi label = %q", s.Labels[model.LocaleVI])
	}
	// Each SKU holds the value of each axis, in axis order: the first of its two values is a Size.
	if first := got.Options[0].Values; !slices.Contains([]string{first[0].ID, first[1].ID}, f.skuByCode(got, "F-1-1").ValueIDs[0]) {
		t.Error("a SKU's first value is not of the first axis")
	}
	if n := f.count(`SELECT count(DISTINCT value_id) FROM sku_option_values WHERE sku_id IN (SELECT id FROM skus WHERE product_id = $1)`, got.ID); n != 5 {
		t.Errorf("%d distinct values in use, want 5", n)
	}
	// The audit names the staff account and lists the SKUs.
	var actor, skus string
	if err := f.admin.QueryRow(ctx, `SELECT actor_user_id::text, after->'skus'::text FROM admin_audit_log WHERE action = 'product.create' AND entity_id = $1`, got.ID).Scan(&actor, &skus); err != nil || actor != f.actor.String() {
		t.Errorf("audit: %q %v (%v)", actor, skus, err)
	}

	// A label in vi only where every value has one; none at all without axes, and one SKU.
	partial := f.create(func(p *model.NewProduct) {
		a := opt("Size", "Dung tích", "a", "b")
		delete(a.Values[1], model.LocaleVI)
		p.CodePrefix, p.Options = "G", []model.OptionInput{a}
		p.Translations = map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Partial")}}
	})
	if f.skuByCode(partial, "G-1").Labels[model.LocaleVI] == "" || f.skuByCode(partial, "G-2").Labels[model.LocaleVI] != "" || f.skuByCode(partial, "G-2").Labels[model.LocaleEN] != "b" {
		t.Errorf("labels %+v", partial.Skus)
	}
	plain := f.create(func(p *model.NewProduct) {
		p.CodePrefix = "H"
		p.Translations = map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Plain")}}
	})
	if len(plain.Skus) != 1 || plain.Skus[0].Code != "H" || len(plain.Skus[0].Labels) != 0 || f.count(`SELECT count(*) FROM sku_translations WHERE sku_id = $1`, plain.Skus[0].ID) != 0 {
		t.Errorf("a product with no axes: %+v", plain.Skus)
	}

	// Bad references and names are refused whole: nothing is left behind.
	before := f.count(`SELECT count(*) FROM products`)
	bad := f.newProduct()
	bad.Fields.CategoryID = ptr(uuid.NewString())
	if _, err := f.svc.CreateProduct(ctx, f.actor, bad); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("unknown category: %v", err)
	}
	bad = f.newProduct()
	bad.Fields.BrandID = ptr(uuid.NewString())
	if _, err := f.svc.CreateProduct(ctx, f.actor, bad); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("unknown brand: %v", err)
	}
	bad = f.newProduct()
	bad.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("!!!")}
	if _, err := f.svc.CreateProduct(ctx, f.actor, bad); !errors.Is(err, model.ErrSlugRequired) {
		t.Errorf("a name with no letters: %v", err)
	}
	bad = f.newProduct()
	bad.CodePrefix = "F" // the codes F-1-1 ... are taken
	bad.Options = []model.OptionInput{opt("Size", "Dung tích", "x")}
	bad.Translations = map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Other"), Slug: ptr("organic-formula")}}
	_, err := f.svc.CreateProduct(ctx, f.actor, bad)
	is(t, "a taken slug", err, model.ErrSlugTaken)
	bad.Translations = map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Other")}}
	bad.CodePrefix = "F"
	bad.Options = nil // a single SKU coded F: free, the first one coded so is fine; then a repeat is taken
	if _, err := f.svc.CreateProduct(ctx, f.actor, bad); err != nil {
		t.Fatal(err)
	}
	bad.Translations = map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Another")}}
	_, err = f.svc.CreateProduct(ctx, f.actor, bad)
	is(t, "a taken SKU code", err, model.ErrSkuCodeTaken)
	if n := f.count(`SELECT count(*) FROM products`); n != before+1 {
		t.Errorf("%d products, want %d: a refused create left rows", n, before+1)
	}
}

func TestAdminAddSkuRefusesDuplicatesAndForeignValues(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	a := f.create(func(p *model.NewProduct) { p.Options = []model.OptionInput{opt("Size", "Dung tích", "400g", "800g")} })
	b := f.create(func(p *model.NewProduct) {
		p.CodePrefix = "B"
		p.Translations = map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Other product")}}
		p.Options = []model.OptionInput{opt("Size", "Dung tích", "1kg")}
	})
	add := func(p model.AdminProduct, code string, values ...string) (model.AdminProduct, error) {
		return f.svc.AddSku(ctx, f.actor, p.ID, p.Version, model.NewSku{ValueIDs: values, Code: code, Price: 90000, WeightGrams: 400})
	}
	v400, v800 := a.Options[0].Values[0].ID, a.Options[0].Values[1].ID

	_, err := add(a, "NEW-1", v400)
	is(t, "an existing combination", err, model.ErrDuplicateCombination)
	f.exec(`UPDATE skus SET is_active = false WHERE product_id = $1`, a.ID)
	_, err = add(a, "NEW-2", v800)
	is(t, "an existing combination whose SKU is inactive", err, model.ErrDuplicateCombination)
	for name, values := range map[string][]string{"no value": nil, "two values for one axis": {v400, v800}, "an unknown value": {uuid.NewString()},
		"a value of another product's axis": {b.Options[0].Values[0].ID}} {
		if _, err := add(a, "NEW-3", values...); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v, want ErrInvalidArgument", name, err)
		}
	}
	if n := f.count(`SELECT count(*) FROM skus WHERE product_id = $1`, a.ID); n != 2 {
		t.Fatalf("%d SKUs after refusals, want 2", n)
	}

	// A new value brings a new combination, which only an explicit AddSku turns into a SKU.
	withValue, err := f.svc.AddOptionValue(ctx, f.actor, a.ID, a.Options[0].ID, a.Version, map[model.Locale]string{model.LocaleEN: "1.5kg"})
	if err != nil || len(withValue.Options[0].Values) != 3 || withValue.Options[0].Values[2].Position != 2 || len(withValue.Skus) != 2 {
		t.Fatalf("AddOptionValue: %+v, %v", withValue.Options, err)
	}
	if _, err := f.svc.AddOptionValue(ctx, f.actor, a.ID, b.Options[0].ID, withValue.Version, map[model.Locale]string{model.LocaleEN: "x"}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a value for another product's axis: %v, want ErrNotFound", err)
	}
	got, err := f.svc.AddSku(ctx, f.actor, a.ID, withValue.Version, model.NewSku{ValueIDs: []string{withValue.Options[0].Values[2].ID}, Code: "F-NEW", Barcode: "12345678", Price: 150000, CompareAt: 180000, WeightGrams: 1500})
	if err != nil || len(got.Skus) != 3 || got.Version != withValue.Version+1 {
		t.Fatalf("AddSku: %v, %+v", err, got)
	}
	if s := f.skuByCode(got, "F-NEW"); s.Barcode != "12345678" || s.CompareAt != 180000 || s.Labels[model.LocaleEN] != "1.5kg" || s.Labels[model.LocaleVI] != "" || s.SortOrder != 2 {
		t.Errorf("new SKU %+v", s)
	}
	// A new combination with a code or a barcode somebody has is refused.
	more, err := f.svc.AddOptionValue(ctx, f.actor, a.ID, a.Options[0].ID, got.Version, map[model.Locale]string{model.LocaleEN: "2kg"})
	if err != nil {
		t.Fatal(err)
	}
	extra := more.Options[0].Values[3].ID
	_, err = f.svc.AddSku(ctx, f.actor, a.ID, more.Version, model.NewSku{ValueIDs: []string{extra}, Code: "F-1", Price: 1, WeightGrams: 1})
	is(t, "a taken SKU code", err, model.ErrSkuCodeTaken)
	_, err = f.svc.AddSku(ctx, f.actor, a.ID, more.Version, model.NewSku{ValueIDs: []string{extra}, Code: "UNIQUE", Barcode: "12345678", Price: 1, WeightGrams: 1})
	is(t, "a taken barcode", err, model.ErrBarcodeTaken)
	// 20 values at most per axis.
	cur := more
	for len(cur.Options[0].Values) < 20 {
		if cur, err = f.svc.AddOptionValue(ctx, f.actor, a.ID, a.Options[0].ID, cur.Version, map[model.Locale]string{model.LocaleEN: "v" + uuid.NewString()[:6]}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.svc.AddOptionValue(ctx, f.actor, a.ID, a.Options[0].ID, cur.Version, map[model.Locale]string{model.LocaleEN: "one too many"}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a 21st value: %v, want ErrInvalidArgument", err)
	}
}

func TestAdminSlugsHistoryTakenAndVersions(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	a := f.create(func(p *model.NewProduct) {
		p.Translations = map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Alpha")}, model.LocaleVI: {Name: ptr("Anpha")}}
	})
	b := f.create(func(p *model.NewProduct) {
		p.CodePrefix = "B"
		p.Translations = map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Beta")}}
	})
	f.rec.reset()
	rename := func(p model.AdminProduct, l model.Locale, slug string) (model.AdminProduct, error) {
		return f.svc.UpdateProduct(ctx, f.actor, p.ID, p.Version, model.ProductFields{}, map[model.Locale]model.TranslationInput{l: {Slug: &slug}})
	}

	a2, err := rename(a, model.LocaleEN, "alpha-new")
	if err != nil || a2.Translations[model.LocaleEN].Slug != "alpha-new" || a2.Version != a.Version+1 || !slices.Equal(a2.SlugHistory, []model.LocalizedSlug{{Locale: model.LocaleEN, Slug: "alpha"}}) {
		t.Fatalf("rename: %v, %+v", err, a2)
	}
	products := repository.NewProducts(f.appPool(""))
	if id, err := products.ResolveSlug(ctx, "alpha", model.LocaleEN); err != nil || id != a.ID { // the old link still finds it (301 to the new slug)
		t.Errorf("old slug resolves to %q, %v", id, err)
	}
	// Every slug the product answers to, old and new, goes from the cache, with the product's pages.
	for _, s := range []string{"alpha", "alpha-new", "anpha"} {
		if !slices.Contains(f.rec.slugs, s) {
			t.Errorf("slug %q was not invalidated: %v", s, f.rec.slugs)
		}
	}
	if !slices.Contains(f.rec.ids, a.ID) {
		t.Errorf("product pages not invalidated: %v", f.rec.ids)
	}

	// Another product's slug is taken: current, in another locale, or in its history; own slug reused across locales is not.
	_, err = rename(b, model.LocaleEN, "alpha-new")
	is(t, "another product's current slug", err, model.ErrSlugTaken)
	_, err = rename(b, model.LocaleEN, "anpha")
	is(t, "another product's slug, in another locale", err, model.ErrSlugTaken)
	_, err = rename(b, model.LocaleEN, "alpha")
	is(t, "another product's old slug", err, model.ErrSlugTaken)
	if n := f.count(`SELECT count(*) FROM product_translations WHERE product_id = $1`, b.ID); n != 1 {
		t.Errorf("a refused rename left a translation: %d", n)
	}
	if got, err := f.svc.UpdateProduct(ctx, f.actor, a2.ID, a2.Version, model.ProductFields{}, map[model.Locale]model.TranslationInput{model.LocaleVI: {Slug: ptr("alpha-new")}}); err != nil || got.Translations[model.LocaleVI].Slug != "alpha-new" {
		t.Errorf("one product may use its slug in both locales: %v", err)
	} else {
		a2 = got
	}
	// A slug that comes back is current again, no longer history.
	back, err := rename(a2, model.LocaleEN, "alpha")
	if err != nil || back.Translations[model.LocaleEN].Slug != "alpha" || slices.Contains(back.SlugHistory, model.LocalizedSlug{Locale: model.LocaleEN, Slug: "alpha"}) ||
		!slices.Contains(back.SlugHistory, model.LocalizedSlug{Locale: model.LocaleEN, Slug: "alpha-new"}) {
		t.Errorf("slug back: %v, %+v", err, back.SlugHistory)
	}

	// Versions: a stale one conflicts, a missing product is not found, and the version moves by one per write.
	_, err = f.svc.UpdateProduct(ctx, f.actor, a.ID, a.Version, model.ProductFields{IsOrganic: ptr(true)}, nil)
	is(t, "a stale version", err, model.ErrVersionConflict)
	if _, err := f.svc.UpdateProduct(ctx, f.actor, uuid.NewString(), 0, model.ProductFields{}, nil); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown product: %v", err)
	}
	var wins, conflicts int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range 6 { // six admins who all read the same version: one wins
		wg.Go(func() {
			_, err := f.svc.UpdateProduct(ctx, f.actor, b.ID, b.Version, model.ProductFields{IsOrganic: ptr(true)}, nil)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				wins++
			} else if errors.Is(err, model.ErrVersionConflict) {
				conflicts++
			} else {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if wins != 1 || conflicts != 5 {
		t.Errorf("%d wins and %d conflicts, want 1 and 5", wins, conflicts)
	}
}

// Two writers of slugs queue behind the slug lock, whatever products and locales they touch: "this slug is
// free" cannot go stale between the check and the commit.
func TestAdminSlugWritersTakeTheSlugLock(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	a := f.create()
	hold, err := f.admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = hold.Rollback(ctx) }) // a failed check must not leave the lock held (the pool would never close)
	if _, err := hold.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(lockProductSlugs)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := f.svc.UpdateProduct(ctx, f.actor, a.ID, a.Version, model.ProductFields{}, map[model.Locale]model.TranslationInput{model.LocaleVI: {Name: ptr("Vi"), Slug: ptr("vi-slug")}})
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("a slug write ran while the slug lock was held: %v", err)
	case <-time.After(400 * time.Millisecond):
	}
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Errorf("after the lock was released: %v", err)
	}
	// A write that touches no slug does not queue behind it.
	hold, _ = f.admin.Begin(ctx)
	t.Cleanup(func() { _ = hold.Rollback(ctx) })
	_, _ = hold.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(lockProductSlugs))
	cur, _ := f.svc.GetProduct(ctx, a.ID)
	go func() {
		_, err := f.svc.UpdateProduct(ctx, f.actor, a.ID, cur.Version, model.ProductFields{IsOrganic: ptr(true)}, nil)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(3 * time.Second):
		t.Error("a write without slugs waited for the slug lock")
	}
	_ = hold.Rollback(ctx)
}

func TestAdminStatusAndListingPrice(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	listing := func(id string) (p *int64) {
		if err := f.admin.QueryRow(ctx, `SELECT listing_price FROM products WHERE id = $1`, id).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	status := func(p model.AdminProduct, to model.ProductStatus) (model.AdminProduct, error) {
		return f.svc.SetProductStatus(ctx, f.actor, p.ID, p.Version, to)
	}
	a := f.create(func(p *model.NewProduct) { p.Options = []model.OptionInput{opt("Size", "Dung tích", "400g", "800g")} })
	f.rec.reset()

	// DRAFT to ARCHIVED is not a move; to ACTIVE sets the listing price in the same transaction.
	_, err := status(a, model.ProductArchived)
	is(t, "DRAFT to ARCHIVED", err, model.ErrInvalidTransition)
	live, err := status(a, model.ProductActive)
	if err != nil || live.Status != model.ProductActive || live.ListingPrice != 100000 {
		t.Fatalf("activate: %v, %+v", err, live)
	}
	if !slices.Contains(f.rec.slugs, "organic-formula") || !slices.Contains(f.rec.ids, a.ID) { // a status change drops the slug keys too
		t.Errorf("a status change invalidated ids %v slugs %v", f.rec.ids, f.rec.slugs)
	}
	_, err = status(live, model.ProductActive)
	is(t, "ACTIVE to ACTIVE", err, model.ErrInvalidTransition)

	// A cheaper SKU lowers the listing price at once; deactivating it raises it again; a restricted product ignores schedules.
	cheap, err := f.svc.AddOptionValue(ctx, f.actor, live.ID, live.Options[0].ID, live.Version, map[model.Locale]string{model.LocaleEN: "200g"})
	if err != nil {
		t.Fatal(err)
	}
	cheap, err = f.svc.AddSku(ctx, f.actor, live.ID, cheap.Version, model.NewSku{ValueIDs: []string{cheap.Options[0].Values[2].ID}, Code: "CHEAP", Price: 40000, WeightGrams: 200})
	if err != nil || cheap.ListingPrice != 40000 || *listing(live.ID) != 40000 {
		t.Fatalf("add a cheaper SKU: %v, listing %d", err, cheap.ListingPrice)
	}
	sku := f.skuByCode(cheap, "CHEAP")
	f.exec(`INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source) VALUES ($1, $2, 10000, now() - interval '1 hour', now() + interval '1 hour', 'CAMPAIGN')`, uuid.NewString(), sku.ID)
	cur, err := f.svc.UpdateSku(ctx, f.actor, live.ID, sku.ID, cheap.Version, model.SkuPatch{Barcode: ptr("")}) // a write of the SKU does not recompute
	if err != nil || *listing(live.ID) != 40000 {
		t.Fatalf("a non-activity SKU change: %v listing %v", err, *listing(live.ID))
	}
	cur, err = f.svc.UpdateProduct(ctx, f.actor, live.ID, cur.Version, model.ProductFields{PromotionRestricted: ptr(false)}, nil) // unchanged value: no refresh needed
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.UpdateProduct(ctx, f.actor, live.ID, cur.Version, model.ProductFields{PromotionRestricted: ptr(true)}, nil)
	is(t, "restrict with a schedule open", err, model.ErrActiveSchedules)
	f.exec(`UPDATE products SET promotion_restricted = true WHERE id = $1`, live.ID) // data from before that rule: the listing price must still ignore the schedule
	free, err := f.svc.UpdateProduct(ctx, f.actor, live.ID, cur.Version, model.ProductFields{PromotionRestricted: ptr(false)}, nil)
	if err != nil || free.ListingPrice != 10000 { // the schedule counts again
		t.Fatalf("unrestrict: %v, %d", err, free.ListingPrice)
	}
	f.exec(`UPDATE products SET promotion_restricted = true WHERE id = $1`, live.ID)
	off, err := f.svc.UpdateSku(ctx, f.actor, live.ID, sku.ID, free.Version, model.SkuPatch{Active: ptr(false)})
	if err != nil || off.ListingPrice != 100000 || *listing(live.ID) != 100000 {
		t.Fatalf("deactivate the cheap SKU: %v, %d", err, off.ListingPrice)
	}

	// The last active SKU of an ACTIVE product stays.
	cur = off
	if cur, err = f.svc.UpdateSku(ctx, f.actor, live.ID, f.skuByCode(cur, "F-1").ID, cur.Version, model.SkuPatch{Active: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.UpdateSku(ctx, f.actor, live.ID, f.skuByCode(cur, "F-2").ID, cur.Version, model.SkuPatch{Active: ptr(false)})
	is(t, "deactivating the last active SKU", err, model.ErrLastActiveSku)
	if n := f.count(`SELECT count(*) FROM skus WHERE product_id = $1 AND is_active`, live.ID); n != 1 {
		t.Errorf("%d active SKUs, want 1", n)
	}
	// Back to DRAFT, a SKU may go off, and then the product cannot be published.
	draft, err := status(cur, model.ProductDraft)
	if err != nil {
		t.Fatal(err)
	}
	last := f.skuByCode(draft, "F-2")
	draft, err = f.svc.UpdateSku(ctx, f.actor, live.ID, last.ID, draft.Version, model.SkuPatch{Active: ptr(false)}) // fine on a DRAFT
	if err != nil {
		t.Fatal(err)
	}
	_, err = status(draft, model.ProductActive)
	is(t, "activation with no active SKU", err, model.ErrActivationRequirements)
}

func TestAdminActivationNeedsAnEnglishTranslation(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.create()
	f.exec(`DELETE FROM product_translations WHERE product_id = $1`, p.ID) // no admin call deletes one; a bad import might
	f.exec(`INSERT INTO product_translations (product_id, locale, name, slug) VALUES ($1, 'vi', 'Vi', 'only-vi')`, p.ID)
	_, err := f.svc.SetProductStatus(ctx, f.actor, p.ID, p.Version, model.ProductActive)
	is(t, "activation without en", err, model.ErrActivationRequirements)
	if st := f.str(`SELECT status FROM products WHERE id = $1`, p.ID); st != "DRAFT" {
		t.Errorf("status %s after a refused activation", st)
	}
	if v := f.count(`SELECT version FROM products WHERE id = $1`, p.ID); v != 0 {
		t.Errorf("version %d: a refused write must roll the bump back", v)
	}
}

func TestAdminUpdatesFieldsTranslationsAndSkus(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.create(func(p *model.NewProduct) { p.Options = []model.OptionInput{opt("Size", "Dung tích", "a", "b")} })
	f.rec.reset()

	got, err := f.svc.UpdateProduct(ctx, f.actor, p.ID, p.Version, model.ProductFields{
		CategoryID: &f.child, Audience: ptr("MOTHER"), AgeMax: ptr(int32(24)), IsBpaFree: ptr(true), Attributes: []byte(`{"origin":"VN"}`),
	}, map[model.Locale]model.TranslationInput{
		model.LocaleVI: {Name: ptr("Tên Việt"), Description: ptr("d")},
		model.LocaleEN: {Name: ptr("Renamed"), Description: ptr("desc")},
	})
	if err != nil || got.Audience != "MOTHER" || got.AgeMax != 24 || !got.IsBpaFree || got.CategoryID != f.child || got.Translations[model.LocaleVI].Slug != "ten-viet" ||
		got.Translations[model.LocaleEN].Slug != "organic-formula" || got.Translations[model.LocaleEN].Name != "Renamed" || string(got.Attributes) != `{"origin": "VN"}` {
		t.Fatalf("update: %v, %+v", err, got)
	}
	if len(got.SlugHistory) != 0 { // a new name does not change the slug; a new translation has no history
		t.Errorf("history %+v", got.SlugHistory)
	}
	if path := f.str(`SELECT category_path::text FROM products WHERE id = $1`, p.ID); path != "{"+f.cat+","+f.child+"}" {
		t.Errorf("category_path after a category change = %s", path)
	}
	// The audit has the changed columns only, with their old values.
	var before, after string
	if err := f.admin.QueryRow(ctx, `SELECT before::text, after::text FROM admin_audit_log WHERE action = 'product.update' AND entity_id = $1`, p.ID).Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	var b, a map[string]any
	_ = json.Unmarshal([]byte(before), &b)
	_ = json.Unmarshal([]byte(after), &a)
	if b["audience"] != "BABY" || a["audience"] != "MOTHER" || a["is_bpa_free"] != true || a["category_id"] != f.child || b["category_id"] != f.cat {
		t.Errorf("audit before %v after %v", b, a)
	}
	if _, ok := a["is_organic"]; ok {
		t.Errorf("an unchanged column in the audit: %v", a)
	}
	if n, ok := a["translations.en"].(map[string]any); !ok || n["name"] != "Renamed" || n["description_changed"] != true {
		t.Errorf("translation audit %v", a)
	}
	// Refused: unknown category, an age range the CHECK refuses, a new translation with no name, a bad slug use.
	cur := got
	_, err = f.svc.UpdateProduct(ctx, f.actor, cur.ID, cur.Version, model.ProductFields{CategoryID: ptr(uuid.NewString())}, nil)
	if !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("unknown category: %v", err)
	}
	_, err = f.svc.UpdateProduct(ctx, f.actor, cur.ID, cur.Version, model.ProductFields{AgeMin: ptr(int32(30))}, nil) // above the stored max 24
	if !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("age range: %v", err)
	}
	if v := f.count(`SELECT version FROM products WHERE id = $1`, p.ID); v != int(cur.Version) {
		t.Errorf("version %d after refused writes, want %d", v, cur.Version)
	}

	// SKU: change, clear, refuse.
	s1, s2 := f.skuByCode(cur, "F-1"), f.skuByCode(cur, "F-2")
	cur, err = f.svc.UpdateSku(ctx, f.actor, p.ID, s1.ID, cur.Version, model.SkuPatch{Code: ptr("NEWCODE"), Barcode: ptr("12345678"), CompareAt: ptr(int64(150000)), WeightGrams: ptr(int32(900)), SortOrder: ptr(int32(5))})
	if err != nil {
		t.Fatal(err)
	}
	if s := f.skuByCode(cur, "NEWCODE"); s.Barcode != "12345678" || s.CompareAt != 150000 || s.WeightGrams != 900 || s.SortOrder != 5 || s.Price != 100000 {
		t.Errorf("sku %+v", s)
	}
	cur, err = f.svc.UpdateSku(ctx, f.actor, p.ID, s1.ID, cur.Version, model.SkuPatch{Barcode: ptr(""), CompareAt: ptr(int64(0))})
	if s := f.skuByCode(cur, "NEWCODE"); err != nil || s.Barcode != "" || s.CompareAt != 0 {
		t.Errorf("cleared: %v %+v", err, s)
	}
	_, err = f.svc.UpdateSku(ctx, f.actor, p.ID, s2.ID, cur.Version, model.SkuPatch{Code: ptr("NEWCODE")})
	is(t, "a taken code", err, model.ErrSkuCodeTaken)
	_, err = f.svc.UpdateSku(ctx, f.actor, p.ID, s1.ID, cur.Version, model.SkuPatch{CompareAt: ptr(int64(100000))}) // not above the price
	if !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("compare-at not above the price: %v", err)
	}
	other := f.create(func(p *model.NewProduct) {
		p.CodePrefix = "O"
		p.Translations = map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Other")}}
	})
	_, err = f.svc.UpdateSku(ctx, f.actor, other.ID, s1.ID, other.Version, model.SkuPatch{Code: ptr("STOLEN")}) // the SKU of another product
	if !errors.Is(err, model.ErrNotFound) {
		t.Errorf("another product's SKU: %v", err)
	}
	if code := f.str(`SELECT sku_code FROM skus WHERE id = $1`, s1.ID); code != "NEWCODE" {
		t.Errorf("a SKU was changed through another product: %s", code)
	}
	// Audit: one row per successful write, entity sku with the product in `after`.
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'sku.update' AND entity_id = $1 AND after->>'product_id' = $2 AND actor_user_id = $3`, s1.ID, p.ID, f.actor); n != 2 {
		t.Errorf("%d sku.update rows, want 2", n)
	}
	app := f.appPool("")
	if _, err := app.Exec(ctx, `UPDATE admin_audit_log SET action = 'x'`); err == nil {
		t.Error("catalog_app updated the audit log")
	}
	if _, err := app.Exec(ctx, `DELETE FROM admin_audit_log`); err == nil {
		t.Error("catalog_app deleted from the audit log")
	}
}

// Nobody acts as uuid.Nil: refused before a transaction, so even a pool that is closed gives the same answer.
func TestAdminRefusesANilActorBeforeTheDatabase(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.create()
	pool := f.appPool("")
	pool.Close()
	repo := service.NewAdmin(repository.NewAdmin(pool, f.rec), model.DefaultTunables)
	id, ok := p.ID, p.Version
	calls := map[string]func() error{
		"CreateProduct": func() error { _, err := repo.CreateProduct(ctx, uuid.Nil, f.newProduct()); return err },
		"UpdateProduct": func() error {
			_, err := repo.UpdateProduct(ctx, uuid.Nil, id, ok, model.ProductFields{}, nil)
			return err
		},
		"SetProductStatus": func() error { _, err := repo.SetProductStatus(ctx, uuid.Nil, id, ok, model.ProductActive); return err },
		"AddOptionValue": func() error {
			_, err := repo.AddOptionValue(ctx, uuid.Nil, id, uuid.NewString(), ok, map[model.Locale]string{model.LocaleEN: "x"})
			return err
		},
		"AddSku": func() error {
			_, err := repo.AddSku(ctx, uuid.Nil, id, ok, model.NewSku{Code: "X", Price: 1, WeightGrams: 1})
			return err
		},
		"UpdateSku": func() error {
			_, err := repo.UpdateSku(ctx, uuid.Nil, id, uuid.NewString(), ok, model.SkuPatch{})
			return err
		},
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("%s with a Nil actor: %v, want ErrUnauthenticated", name, err)
		}
	}
}

// After a commit, readers see the new values at once: the product's pages and every old and new slug are gone
// from the cache. Run on Redis and Dragonfly.
func TestAdminWritesInvalidateTheRealCache(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		c, err := cache.Open(url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		pool := f.appPool("")
		cached := repository.NewCachedProducts(repository.NewProducts(pool), c, slog.New(slog.DiscardHandler))
		svc := service.NewAdmin(repository.NewAdmin(pool, cached), model.DefaultTunables)
		suffix := uuid.NewString()[:8]
		p, err := svc.CreateProduct(ctx, f.actor, func() model.NewProduct {
			n := f.newProduct()
			n.CodePrefix = "C" + suffix
			n.Translations = map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Cache " + suffix)}, model.LocaleVI: {Name: ptr("Bộ nhớ " + suffix)}}
			return n
		}())
		if err != nil {
			t.Fatal(err)
		}
		p, err = svc.SetProductStatus(ctx, f.actor, p.ID, p.Version, model.ProductActive)
		if err != nil {
			t.Fatal(err)
		}
		enOld, viOld := p.Translations[model.LocaleEN].Slug, p.Translations[model.LocaleVI].Slug
		prime := func() {
			for _, l := range model.SupportedLocales() {
				if _, err := cached.GetProduct(ctx, p.ID, l); err != nil {
					t.Fatal(err)
				}
				for _, s := range []string{enOld, viOld, "cache-new-" + suffix} {
					_, _ = cached.ResolveSlug(ctx, s, l) // a miss is not cached
				}
			}
		}
		keys := func(slugs ...string) (out []string) {
			for _, l := range []string{"vi", "en"} {
				out = append(out, "catalog:product:v1:"+p.ID+":"+l)
				for _, s := range slugs {
					out = append(out, "catalog:slug:v1:"+l+":"+s)
				}
			}
			return out
		}
		present := func(ks []string) (n int) {
			for _, k := range ks {
				if _, ok, err := c.Get(ctx, k); err != nil {
					t.Fatal(err)
				} else if ok {
					n++
				}
			}
			return n
		}
		prime()
		if n := present(keys(enOld, viOld)); n != 6 {
			t.Fatalf("%d keys cached after priming, want 6", n)
		}

		// A rename: read-after-write sees the new slug and name; the old slug still resolves, to the new page.
		newSlug := "cache-new-" + suffix
		p, err = svc.UpdateProduct(ctx, f.actor, p.ID, p.Version, model.ProductFields{}, map[model.Locale]model.TranslationInput{model.LocaleEN: {Name: ptr("Brand new"), Slug: &newSlug}})
		if err != nil {
			t.Fatal(err)
		}
		if n := present(keys(enOld, viOld)); n != 0 {
			t.Errorf("%d keys survived a rename", n)
		}
		got, err := cached.GetProduct(ctx, p.ID, model.LocaleEN)
		if err != nil || got.Name != "Brand new" || got.Slug != newSlug {
			t.Errorf("read after write: %+v, %v", got, err)
		}
		if id, err := cached.ResolveSlug(ctx, enOld, model.LocaleEN); err != nil || id != p.ID {
			t.Errorf("the old slug: %q %v", id, err)
		}

		// A status change drops the slug keys as well as the pages.
		prime()
		if present(keys(enOld, newSlug)) < 6 {
			t.Fatal("priming did not cache")
		}
		if _, err = svc.SetProductStatus(ctx, f.actor, p.ID, p.Version, model.ProductArchived); err != nil {
			t.Fatal(err)
		}
		if n := present(keys(enOld, viOld, newSlug)); n != 0 {
			t.Errorf("%d keys survived a status change", n)
		}
	})
}

// A PATCH that changes nothing leaves no trace: no bump, no audit row, nothing invalidated; the audit lists
// attributes only when they differ (an equal object in other formatting is not a change).
func TestAdminNoOpUpdateLeavesNoTrace(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.create(func(p *model.NewProduct) { p.Fields.Attributes = []byte(`{"origin":"VN"}`) })
	f.rec.reset()
	same, err := f.svc.UpdateProduct(ctx, f.actor, p.ID, p.Version, model.ProductFields{
		Audience: ptr("BABY"), Attributes: []byte(`{ "origin" : "VN" }`),
	}, nil)
	if err != nil || same.Version != p.Version {
		t.Fatalf("no-op: %v, version %d want %d", err, same.Version, p.Version)
	}
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'product.update' AND entity_id = $1`, p.ID); n != 0 || f.rec.invalidated != 0 {
		t.Errorf("a no-op left %d audit rows and %d invalidations", n, f.rec.invalidated)
	}
	if _, err := f.svc.UpdateProduct(ctx, f.actor, p.ID, p.Version+5, model.ProductFields{}, nil); !errors.Is(err, model.ErrVersionConflict) {
		t.Errorf("a no-op with a stale version: %v", err)
	}
	got, err := f.svc.UpdateProduct(ctx, f.actor, p.ID, p.Version, model.ProductFields{IsOrganic: ptr(true), Attributes: []byte(`{"origin":"VN"}`)}, nil)
	if err != nil || got.Version != p.Version+1 {
		t.Fatal(err)
	}
	if a := f.str(`SELECT after::text FROM admin_audit_log WHERE action = 'product.update' AND entity_id = $1`, p.ID); strings.Contains(a, "attributes") || !strings.Contains(a, "is_organic") {
		t.Errorf("audit %s: attributes listed though equal", a)
	}
}

// A status change or a description edit writes no slug, so it does not queue behind the slug lock.
func TestAdminWritesWithoutSlugsSkipTheSlugLock(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.create()
	hold, err := f.admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = hold.Rollback(ctx) })
	if _, err := hold.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(lockProductSlugs)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		a, err := f.svc.SetProductStatus(ctx, f.actor, p.ID, p.Version, model.ProductActive)
		if err == nil {
			_, err = f.svc.UpdateProduct(ctx, f.actor, p.ID, a.Version, model.ProductFields{}, map[model.Locale]model.TranslationInput{model.LocaleEN: {Description: ptr("d")}})
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(3 * time.Second):
		t.Error("a write without a slug waited for the slug lock")
	}
}
