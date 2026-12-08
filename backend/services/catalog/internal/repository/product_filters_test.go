package repository_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
)

// B2.10b: sorts, filters and price facets of the listing, against Postgres, with an independent
// in-Go oracle. Synthetic data: ties on price and on sold_count on purpose.

type spec struct {
	name     string
	cat      string
	price    int64
	audience string
	ageMin   int32
	ageMax   int32 // 32767 = no upper limit
	sold     int32
	noStats  bool // no product_stats row yet (the job runs once a minute)
	status   string
}

func tid(n int) string { return fmt.Sprintf("0192f5b0-0000-7000-8000-%012d", n) }

var (
	catR, catA, catB = tid(1), tid(2), tid(3) // R is the parent of the leaves A and B
	catalogSpecs     = []spec{
		{name: "a1", cat: catA, price: 100000, audience: "BABY", ageMax: 32767, sold: 5},
		{name: "a2", cat: catA, price: 199999, audience: "BABY", ageMax: 6, sold: 5}, // same sold as a1: id breaks the tie
		{name: "a3", cat: catA, price: 200000, audience: "BABY", ageMin: 6, ageMax: 12, sold: 9},
		{name: "a4", cat: catA, price: 200000, audience: "BABY", ageMin: 12, ageMax: 24, sold: 0}, // same price as a3
		{name: "a5", cat: catA, price: 500000, audience: "MOTHER", ageMax: 32767, sold: 3},
		{name: "ax", cat: catA, price: 250000, audience: "BABY", ageMax: 32767, noStats: true}, // not in the bestseller sort yet
		{name: "ad", cat: catA, price: 0, audience: "BABY", ageMax: 32767, status: "DRAFT"},
		{name: "b1", cat: catB, price: 499999, audience: "BABY", ageMin: 24, ageMax: 36, sold: 7},
		{name: "b2", cat: catB, price: 1000000, audience: "PREGNANCY", ageMax: 32767, sold: 7},
		{name: "b3", cat: catB, price: 999999, audience: "BABY", ageMax: 32767, sold: 1},
		{name: "b4", cat: catB, price: 1500000, audience: "BABY", ageMin: 6, ageMax: 12, sold: 2},
		{name: "r1", cat: catR, price: 300000, audience: "BABY", ageMax: 6, sold: 4}, // directly in the parent
	}
)

func (s spec) id() string {
	return tid(100 + slices.IndexFunc(catalogSpecs, func(x spec) bool { return x.name == s.name }))
}

func seedListing(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`UPDATE products SET status = 'ARCHIVED'`) // the shared seed would mix into every list
	exec(`INSERT INTO categories (id, parent_id, path) VALUES ($1, NULL, ARRAY[$1]::uuid[]),
	        ($2, $1, ARRAY[$1, $2]::uuid[]), ($3, $1, ARRAY[$1, $3]::uuid[])`, catR, catA, catB)
	for _, s := range catalogSpecs {
		path := []string{catR}
		if s.cat != catR {
			path = append(path, s.cat)
		}
		status := cmpOr(s.status, "ACTIVE")
		var price *int64
		if s.price > 0 {
			price = &s.price
		}
		exec(`INSERT INTO products (id, brand_id, category_id, category_path, status, audience, age_min_months, age_max_months, listing_price)
		      VALUES ($1, $2, $3, $4::uuid[], $5, $6, $7, $8, $9)`, s.id(), nhaBe.ID, s.cat, path, status, s.audience, s.ageMin, s.ageMax, price)
		exec(`INSERT INTO product_translations (product_id, locale, name, slug) VALUES ($1, 'en', $2, $2)`, s.id(), s.name)
		if !s.noStats {
			exec(`INSERT INTO product_stats (product_id, category_id, sold_count) VALUES ($1, $2, $3)`, s.id(), s.cat, s.sold)
		}
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// matches re-implements the filters in Go; category: "" or a category id (R matches its leaves).
func matches(s spec, cat string, f model.ProductFilter, ignorePrice bool) bool {
	if s.status != "" {
		return false
	}
	if cat != "" && cat != catR && s.cat != cat {
		return false
	}
	if !ignorePrice && ((f.MinPrice != nil && s.price < *f.MinPrice) || (f.MaxPrice != nil && s.price > *f.MaxPrice)) {
		return false
	}
	if f.AgeFrom != nil && (s.audience != "BABY" || s.ageMin >= *f.AgeTo || s.ageMax <= *f.AgeFrom) {
		return false
	}
	return f.Audience == "" || string(f.Audience) == s.audience
}

func oracle(cat string, sort model.ProductSort, f model.ProductFilter) []string {
	var rows []spec
	for _, s := range catalogSpecs {
		if matches(s, cat, f, false) && (sort != model.SortBestseller || !s.noStats) {
			rows = append(rows, s)
		}
	}
	slices.SortFunc(rows, func(a, b spec) int {
		switch sort {
		case model.SortPriceDesc:
			return cmpInt(b.price, a.price, b.id(), a.id())
		case model.SortBestseller:
			return cmpInt(int64(b.sold), int64(a.sold), a.id(), b.id())
		default:
			return cmpInt(a.price, b.price, a.id(), b.id())
		}
	})
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.id()
	}
	return out
}

func cmpInt(a, b int64, ida, idb string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return map[bool]int{true: -1, false: 1}[ida < idb]
}

// walk pages with a page size of 2 the way the service does: one extra row, cursor from the last kept one.
func walk(t *testing.T, products *repository.Products, q model.ProductQuery) []string {
	t.Helper()
	q.Locale, q.Limit = model.LocaleEN, 3
	var out []string
	for range 20 {
		rows, err := products.ListActiveProducts(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		page := rows[:min(2, len(rows))]
		out = append(out, ids(page)...)
		if len(rows) <= 2 {
			return out
		}
		last := page[1]
		q.After = &model.ProductCursor{Sort: q.Sort, ListingPrice: last.ListingPrice, SoldCount: last.SoldCount, ID: last.ID}
	}
	t.Fatal("the cursor does not advance")
	return nil
}

func i64(n int64) *int64 { return &n }
func i32(n int32) *int32 { return &n }

func TestListingSortsFiltersAndFacets(t *testing.T) {
	pool := newDB(t)
	seedListing(t, pool)
	products := repository.NewProducts(pool)
	ctx := context.Background()

	filters := map[string]model.ProductFilter{
		"none":         {},
		"price range":  {MinPrice: i64(200000), MaxPrice: i64(500000)},
		"min only":     {MinPrice: i64(500000)},
		"age 6-12":     {AgeFrom: i32(6), AgeTo: i32(12)},
		"age 0-1":      {AgeFrom: i32(0), AgeTo: i32(1)},
		"mother":       {Audience: model.AudienceMother},
		"pregnancy":    {Audience: model.AudiencePregnancy},
		"age + price":  {AgeFrom: i32(6), AgeTo: i32(12), MinPrice: i64(300000)},
		"nothing fits": {MinPrice: i64(9000000)},
	}
	t.Run("every sort pages the whole set without a duplicate or a gap", func(t *testing.T) {
		for _, sort := range []model.ProductSort{model.SortPriceAsc, model.SortPriceDesc, model.SortBestseller} {
			for _, c := range []struct {
				cat  string
				leaf bool
			}{{"", false}, {catR, false}, {catA, true}, {catA, false}, {catB, true}, {catB, false}} {
				for name, f := range filters {
					got := walk(t, products, model.ProductQuery{CategoryID: c.cat, CategoryIsLeaf: c.leaf, Sort: sort, Filter: f})
					if want := oracle(c.cat, sort, f); !slices.Equal(got, want) {
						t.Errorf("sort %q category %q leaf=%v filter %s:\n got %v\nwant %v", sort, c.cat, c.leaf, name, got, want)
					}
				}
			}
		}
	})

	byName := func(names ...string) []string {
		var out []string
		for _, n := range names {
			out = append(out, spec{name: n}.id())
		}
		return out
	}
	t.Run("hand-checked orders and filters", func(t *testing.T) {
		list := func(sort model.ProductSort, f model.ProductFilter) []string {
			return walk(t, products, model.ProductQuery{Sort: sort, Filter: f})
		}
		for name, c := range map[string]struct {
			sort model.ProductSort
			f    model.ProductFilter
			want []string
		}{
			"price descending, ties by id descending":                                    {model.SortPriceDesc, model.ProductFilter{MinPrice: i64(200000), MaxPrice: i64(500000)}, byName("a5", "b1", "r1", "ax", "a4", "a3")},
			"bestseller, ties by id, no stats row":                                       {model.SortBestseller, model.ProductFilter{}, byName("a3", "b1", "b2", "a1", "a2", "r1", "a5", "b4", "b3", "a4")},
			"price bounds are inclusive":                                                 {model.SortPriceAsc, model.ProductFilter{MinPrice: i64(200000), MaxPrice: i64(200000)}, byName("a3", "a4")},
			"age window is half-open, open-ended ones count, mother and pregnancy never": {model.SortPriceAsc, model.ProductFilter{AgeFrom: i32(6), AgeTo: i32(12)}, byName("a1", "a3", "ax", "b3", "b4")},
			"audience mother":    {model.SortPriceAsc, model.ProductFilter{Audience: model.AudienceMother}, byName("a5")},
			"audience pregnancy": {model.SortPriceAsc, model.ProductFilter{Audience: model.AudiencePregnancy}, byName("b2")},
		} {
			if got := list(c.sort, c.f); !slices.Equal(got, c.want) {
				t.Errorf("%s:\n got %v\nwant %v", name, got, c.want)
			}
		}
	})

	t.Run("price facets ignore the price filter but keep category, age and audience", func(t *testing.T) {
		bounds := [3]int64{200000, 500000, 1000000}
		for name, c := range map[string]struct {
			q    model.ProductQuery
			want [4]int64
		}{
			"leaf A, boundaries 199999 / 200000 / 500000": {model.ProductQuery{CategoryID: catA, CategoryIsLeaf: true}, [4]int64{2, 3, 1, 0}},
			"leaf B":                  {model.ProductQuery{CategoryID: catB, CategoryIsLeaf: true}, [4]int64{0, 1, 1, 2}},
			"parent R":                {model.ProductQuery{CategoryID: catR}, [4]int64{2, 5, 2, 2}},
			"price filter is ignored": {model.ProductQuery{CategoryID: catA, CategoryIsLeaf: true, Filter: model.ProductFilter{MinPrice: i64(300000), MaxPrice: i64(400000)}}, [4]int64{2, 3, 1, 0}},
			"age filter is kept":      {model.ProductQuery{CategoryID: catR, Filter: model.ProductFilter{AgeFrom: i32(6), AgeTo: i32(12)}}, [4]int64{1, 2, 1, 1}},
			"audience is kept":        {model.ProductQuery{Filter: model.ProductFilter{Audience: model.AudienceMother}}, [4]int64{0, 0, 1, 0}},
		} {
			got, err := products.PriceBucketCounts(ctx, c.q, bounds)
			if err != nil || got != c.want {
				t.Errorf("%s: %v, %v; want %v", name, got, err, c.want)
			}
			var want [4]int64 // and the same through the oracle
			for _, s := range catalogSpecs {
				if matches(s, c.q.CategoryID, c.q.Filter, true) {
					want[bucket(s.price, bounds)]++
				}
			}
			if got != want {
				t.Errorf("%s: %v differs from the oracle %v", name, got, want)
			}
		}
	})
}

func bucket(price int64, b [3]int64) int {
	for i, bound := range b {
		if price < bound {
			return i
		}
	}
	return len(b)
}

func TestCategoryHasChildren(t *testing.T) {
	pool := newDB(t)
	seedListing(t, pool)
	if _, err := pool.Exec(context.Background(), `UPDATE categories SET is_active = false WHERE id IN ($1, $2)`, catA, catB); err != nil {
		t.Fatal(err)
	}
	cats := repository.NewCategories(pool)
	for name, c := range map[string]struct {
		id   string
		want bool
	}{"parent whose children are all inactive": {catR, true}, "leaf": {catA, false}, "unknown id": {tid(999), false}} {
		if got, err := cats.HasChildren(context.Background(), c.id); err != nil || got != c.want {
			t.Errorf("%s: %v, %v; want %v", name, got, err, c.want)
		}
	}
}
