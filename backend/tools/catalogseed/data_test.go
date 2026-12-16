package main

import (
	"fmt"
	"strings"
	"testing"
)

const sourcesPath = "../../services/catalog/seed/sources.json"

// The committed catalog itself must be valid: this is what `go run ./tools/catalogseed` loads.
func TestCommittedSourcesAreValid(t *testing.T) {
	src, err := loadSources(sourcesPath)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 12; i++ { // the frontend mock's ids (B2.2)
		if _, ok := src.product(fmt.Sprintf("p%d", i)); !ok {
			t.Errorf("p%d is missing", i)
		}
	}
}

func TestValidateRejects(t *testing.T) {
	valid := func() sources {
		return sources{
			Brands:     []brand{{Key: "b", Name: "B"}},
			Categories: []category{{Key: "c", VI: "Cha", EN: "Parent"}, {Key: "k", Parent: "c", VI: "Con", EN: "Child"}},
			Products: []product{
				{Key: "p1", Category: "k", Brand: "b", VI: "Sữa A", EN: "Milk A", Price: 100, WeightG: 1, Age: []int{0, 12}},
				{Key: "p2", Category: "c", Brand: "b", VI: "Sữa B", EN: "Milk B", Price: 100, WeightG: 1, Audience: "MOTHER"},
			},
		}
	}
	if err := valid().validate(); err != nil {
		t.Fatalf("the baseline must be valid: %v", err)
	}
	for name, tc := range map[string]struct {
		mutate func(*sources)
		want   string
	}{
		"unknown brand":          {func(s *sources) { s.Products[0].Brand = "x" }, "unknown brand"},
		"unknown category":       {func(s *sources) { s.Products[0].Category = "x" }, "unknown category"},
		"parent after child":     {func(s *sources) { s.Categories[0], s.Categories[1] = s.Categories[1], s.Categories[0] }, "parent"},
		"duplicate product key":  {func(s *sources) { s.Products[1].Key = "p1" }, "duplicate"},
		"same slug, same locale": {func(s *sources) { s.Products[1].VI = "Sữa  A" }, "slug"},
		"vi slug equals en slug": {func(s *sources) { s.Products[0].EN = "Sua A" }, "same slug"},
		"no price":               {func(s *sources) { s.Products[0].Price = 0 }, "price"},
		"compare_at not higher":  {func(s *sources) { s.Products[0].CompareAt = 100 }, "compare_at"},
		"empty age range":        {func(s *sources) { s.Products[0].Age = []int{12, 12} }, "age"},
		"bad audience":           {func(s *sources) { s.Products[0].Audience = "DAD" }, "audience"},
		"no weight":              {func(s *sources) { s.Products[0].WeightG = 0 }, "weight"},
		"origin not ISO alpha-2": {func(s *sources) { s.Brands[0].Origin = "VNM" }, "origin"},
		"product without en":     {func(s *sources) { s.Products[0].EN = "" }, "en name is required"},
		"category without en":    {func(s *sources) { s.Categories[1].EN = " " }, "en name is required"},
	} {
		t.Run(name, func(t *testing.T) {
			s := valid()
			tc.mutate(&s)
			err := s.validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("validate() = %v, want an error mentioning %q", err, tc.want)
			}
		})
	}
}

// en is required, vi optional (docs/database-design.html §2.3): entries without vi are valid,
// and two of them do not collide on an empty vi slug.
func TestValidateAcceptsMissingVI(t *testing.T) {
	s := sources{
		Brands:     []brand{{Key: "b", Name: "B"}},
		Categories: []category{{Key: "c", EN: "Parent"}, {Key: "k", Parent: "c", EN: "Child"}},
		Products: []product{
			{Key: "p1", Category: "k", Brand: "b", EN: "Milk A", Price: 100, WeightG: 1},
			{Key: "p2", Category: "c", Brand: "b", EN: "Milk B", Price: 100, WeightG: 1},
		},
	}
	if err := s.validate(); err != nil {
		t.Errorf("validate() = %v, want nil", err)
	}
}

// A name that is the same in both languages (a brand and a model number) is not an untranslated
// copy: only a vi name that differs from en yet slugs identically is suspicious (diacritics only).
func TestValidateAcceptsIdenticalNames(t *testing.T) {
	s := sources{
		Brands:     []brand{{Key: "b", Name: "B"}},
		Categories: []category{{Key: "c", VI: "Cha", EN: "Parent"}},
		Products:   []product{{Key: "p1", Category: "c", Brand: "b", VI: "Pigeon PPSU 240ml", EN: "Pigeon PPSU 240ml", Price: 100, WeightG: 1}},
	}
	if err := s.validate(); err != nil {
		t.Errorf("validate() = %v, want nil", err)
	}
}

func TestIDsAreStableAndDistinct(t *testing.T) {
	// Golden value: changing the namespace or the name format would orphan every row already
	// seeded into a dev database, and re-runs would duplicate them instead of updating.
	if got, want := seedID("product", "p1"), "6814bc45-2a29-5e94-b8a6-1a3ec3901e8f"; got != want {
		t.Errorf("seedID(product, p1) = %s, want %s", got, want)
	}
	if seedID("product", "p1") == seedID("sku", "p1") {
		t.Error("the kind is part of the name: a product and its SKU must not share an id")
	}
}

// Crawled descriptions are the source site's SEO snippets: template tokens left unfilled and
// the retailer's own sales lines. Only the product facts may reach our catalog.
func TestCleanDescription(t *testing.T) {
	for in, want := range map[string]string{
		"Nước thạch Jelly 135g giá [price_product ], bổ sung vitamin, ít calo. Có tại [count_store] siêu thị. Mua Online giao nhanh tận nhà.": "Nước thạch Jelly 135g, bổ sung vitamin, ít calo.",
		"Máy đo huyết áp Microlife B2 chính xác. Có mặt tại 500+ siêu thị Con Cưng, giao hàng nhanh.":                                         "Máy đo huyết áp Microlife B2 chính xác.",
		"Áo bé trai tay ngắn, cotton mềm mại cho bé 1-6 tuổi. Mua ngay!":                                                                      "Áo bé trai tay ngắn, cotton mềm mại cho bé 1-6 tuổi.",
		"Sữa hộp 1.5kg dinh dưỡng đầy đủ. Mua ngay!":                                                                                          "Sữa hộp 1.5kg dinh dưỡng đầy đủ.",
		"Giao hàng nhanh. Mua ngay!": "",
		"":                           "",
		"Không có gì cần bỏ.":        "Không có gì cần bỏ.",
		// a price written into the text goes stale the day the price changes
		"Bánh gạo vị tảo, giá 126.750đ thơm ngon, bổ dưỡng.":      "Bánh gạo vị tảo, thơm ngon, bổ dưỡng.",
		"Sữa Mom 900g hương Vani giá tốt 1.018.000đ, rất thơm.":   "Sữa Mom 900g hương Vani, rất thơm.",
		"Miếng lót Bobby size NB giá rẻ 119.000đ thấm hút nhanh.": "Miếng lót Bobby size NB thấm hút nhanh.",
	} {
		if got := cleanDescription(in); got != want {
			t.Errorf("cleanDescription(%q)\n got  %q\n want %q", in, got, want)
		}
	}
}
