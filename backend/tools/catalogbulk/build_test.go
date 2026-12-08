package main

import (
	"slices"
	"testing"
)

func fixture() input {
	return input{
		crawled: map[string]crawledRec{
			"c0001": {Name: "Sữa Meiji Infant Formula 800g (0–12 tháng)", Brand: "Meiji", Price: 575000, URL: "https://x.test/sua-bot/meiji-800g-1.html"},
			"c0002": {Name: "Áo bé trai Animo (1-6Y)", Brand: "Animo", Price: 90000, URL: "https://x.test/thoi-trang-tre-em/ao-animo-2.html"},
			"c0003": {Name: "Đồ chơi lạ", Brand: "", Price: 50000, URL: "https://x.test/do-choi-em-be/do-choi-3.html"},
			"c0004": {Name: "Hàng đã có", Brand: "Bobby", Price: 10000, URL: "https://x.test/bim-ta-khuyen-mai/bobby-4.html"},
			"c0005": {Name: "Không giá", Brand: "Bobby", Price: 0, URL: "https://x.test/bim-ta-khuyen-mai/khong-gia-5.html"},
			"c0006": {Name: "Áo bé trai Animo (1-6Y)", Brand: "Animo", Price: 95000, URL: "https://x.test/thoi-trang-tre-em/ao-animo-6.html"}, // same name as c0002
		},
		base: baseFile{
			Brands:     []brand{{Key: "animo", Name: "Animo", Origin: "VN"}, {Key: "other", Name: "Thương hiệu khác"}},
			Categories: []category{{Key: "sua", VI: "Sữa & dinh dưỡng", EN: "Milk & nutrition", Sort: 1}, {Key: "sua-cong-thuc", Parent: "sua", VI: "Sữa công thức", EN: "Infant formula", Sort: 1}},
			Products:   []baseProduct{{Key: "p4", Path: "bim-ta-khuyen-mai/bobby-4.html", VI: "Hàng đã có", EN: "Already here"}},
		},
		en: map[string]string{
			"c0001": "Meiji Infant Formula 800g (0–12 months)",
			"c0002": "Animo boys' top (1-6Y)",
			"c0003": "Odd toy",
			"c0006": "Animo boys' top (1-6Y)",
		},
	}
}

func TestBuildClassifiesAndSkips(t *testing.T) {
	res := build(fixture())
	if len(res.todo) != 0 {
		t.Fatalf("todo = %v", res.todo)
	}
	keys := []string{}
	for _, p := range res.out.Products {
		keys = append(keys, p.Key)
	}
	if !slices.Equal(keys, []string{"c0001", "c0002", "c0003", "c0006"}) {
		t.Fatalf("products = %v (c0004 is already in the committed catalog, c0005 has no price)", keys)
	}
	if res.skipped["c0004"] == "" || res.skipped["c0005"] == "" {
		t.Errorf("skipped = %v", res.skipped)
	}

	p := res.out.Products[0]
	if p.Category != "sua-cong-thuc" || p.Brand != "meiji" || p.Price != 575000 || p.WeightG != 800 || p.ShelfLifeMonths != 18 ||
		!p.PromotionRestricted || !slices.Equal(p.Age, []int{0, 12}) || p.Audience != "" || p.VI != "Sữa Meiji Infant Formula 800g (0–12 tháng)" {
		t.Errorf("c0001 = %+v", p)
	}
	if q := res.out.Products[1]; q.Category != "quanao" || q.Brand != "animo" || !slices.Equal(q.Age, []int{12, 72}) || q.ShelfLifeMonths != 0 {
		t.Errorf("c0002 = %+v", q)
	}
	if r := res.out.Products[2]; r.Brand != "other" || r.Category != "dochoi" {
		t.Errorf("c0003 = %+v", r)
	}
}

func TestBuildReusesBaseBrandsAndCategoriesAndAddsOnlyWhatIsUsed(t *testing.T) {
	res := build(fixture())
	brands := map[string]brand{}
	for _, b := range res.out.Brands {
		brands[b.Key] = b
	}
	if brands["animo"].Origin != "VN" {
		t.Errorf("a base brand keeps its own entry: %+v", brands["animo"])
	}
	if brands["meiji"].Name != "Meiji" || brands["other"].Name != "Thương hiệu khác" || len(brands) != 3 {
		t.Errorf("brands = %+v", brands)
	}
	cats := map[string]category{}
	for _, c := range res.out.Categories {
		cats[c.Key] = c
	}
	if cats["sua-cong-thuc"].Parent != "sua" || cats["khac"].VI == "" || cats["tam-goi"].VI == "" {
		t.Errorf("categories = %+v", cats)
	}
	// parents are listed before their children, as catalogseed requires
	pos := map[string]int{}
	for i, c := range res.out.Categories {
		pos[c.Key] = i
	}
	for _, c := range res.out.Categories {
		if c.Parent != "" && pos[c.Parent] > pos[c.Key] {
			t.Errorf("category %s listed before its parent %s", c.Key, c.Parent)
		}
	}
}

// vi and en names must not collide: the schema makes (locale, slug) unique.
func TestBuildKeepsSlugsUnique(t *testing.T) {
	res := build(fixture())
	seen := map[string]string{}
	for _, p := range res.out.Products {
		for locale, name := range map[string]string{"vi": p.VI, "en": p.EN} {
			k := locale + "/" + slugOf(name)
			if prev, dup := seen[k]; dup {
				t.Errorf("%s and %s share the slug %s", p.Key, prev, k)
			}
			seen[k] = p.Key
		}
	}
	// c0002 and c0006 had the same name: the later one is told apart by the site's product id
	if got := res.out.Products[3].VI; got != "Áo bé trai Animo (1-6Y) 6" {
		t.Errorf("c0006 vi = %q", got)
	}
}

func TestBuildListsWhatNeedsATranslation(t *testing.T) {
	in := fixture()
	delete(in.en, "c0002")
	delete(in.en, "c0003")
	res := build(in)
	if len(res.todo) != 2 || res.todo[0].Key != "c0002" || res.todo[1].Key != "c0003" || res.todo[0].VI != "Áo bé trai Animo (1-6Y)" {
		t.Errorf("todo = %+v", res.todo)
	}
	for _, p := range res.out.Products {
		if p.Key == "c0002" || p.Key == "c0003" {
			t.Errorf("%s has no English name and must not be emitted", p.Key)
		}
	}
}

func TestBuildSkipsOverlongAndBlankNames(t *testing.T) {
	in := fixture()
	long := ""
	for i := 0; i < 201; i++ {
		long += "a"
	}
	in.crawled["c0007"] = crawledRec{Name: long, Brand: "X", Price: 1, URL: "https://x.test/do-choi-em-be/x-7.html"}
	in.crawled["c0008"] = crawledRec{Name: "   ", Brand: "X", Price: 1, URL: "https://x.test/do-choi-em-be/y-8.html"}
	res := build(in)
	if res.skipped["c0007"] == "" || res.skipped["c0008"] == "" {
		t.Errorf("skipped = %v", res.skipped)
	}
}

func TestBuildSkipsWhatIsNotAProduct(t *testing.T) {
	in := fixture()
	in.crawled["c0009"] = crawledRec{Name: "Gói Hội Viên Pink MOM", Brand: "X", Price: 99000, URL: "https://x.test/ung-dung-me-va-be/goi-9.html"}
	in.en["c0009"] = "Membership"
	res := build(in)
	if res.skipped["c0009"] == "" {
		t.Errorf("skipped = %v", res.skipped)
	}
}

// brands.slug is unique and comes from the name: two keys must never share a name's slug.
func TestBuildMergesBrandsWithTheSameSlug(t *testing.T) {
	in := fixture()
	in.crawled["c0010"] = crawledRec{Name: "Hàng X", Brand: "Thương hiệu khác", Price: 1000, URL: "https://x.test/do-choi-em-be/x-10.html"}
	in.crawled["c0011"] = crawledRec{Name: "Hàng Y", Brand: "ANIMO", Price: 1000, URL: "https://x.test/do-choi-em-be/y-11.html"}
	in.en["c0010"], in.en["c0011"] = "Item X", "Item Y"
	res := build(in)
	slugs := map[string]string{}
	for _, b := range res.out.Brands {
		if prev, dup := slugs[slugOf(b.Name)]; dup {
			t.Errorf("brands %s and %s share the slug %q", prev, b.Key, slugOf(b.Name))
		}
		slugs[slugOf(b.Name)] = b.Key
	}
	for _, p := range res.out.Products {
		if p.Key == "c0010" && p.Brand != "other" {
			t.Errorf("c0010 brand = %q, want the base \"other\" brand", p.Brand)
		}
		if p.Key == "c0011" && p.Brand != "animo" {
			t.Errorf("c0011 brand = %q, want animo", p.Brand)
		}
	}
}

// A crawled brand that maps to a base brand's identifier is that brand, even if spelled differently.
func TestBuildReusesABaseBrandByIdentifier(t *testing.T) {
	in := fixture()
	in.base.Brands = append(in.base.Brands, brand{Key: "beanstalk", Name: "Bean Stalk", Origin: "JP"})
	in.crawled["c0012"] = crawledRec{Name: "Hàng Z", Brand: "Beanstalk", Price: 1000, URL: "https://x.test/do-choi-em-be/z-12.html"}
	in.en["c0012"] = "Item Z"
	res := build(in)
	n := 0
	for _, b := range res.out.Brands {
		if b.Key == "beanstalk" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d brands with that identifier, want 1", n)
	}
}

// catalogseed rejects a vi name that differs from its en name yet slugs the same (a translation
// that only lost its diacritics): the build must not emit that.
func TestBuildNeverEmitsAViEnSlugClash(t *testing.T) {
	in := fixture()
	in.crawled["c0013"] = crawledRec{Name: "Tã Bobby 42", Brand: "Bobby", Price: 1000, URL: "https://x.test/bim-ta-khuyen-mai/ta-13.html"}
	in.en["c0013"] = "Ta Bobby 42"
	for _, p := range build(in).out.Products {
		if p.VI != "" && p.VI != p.EN && slugOf(p.VI) == slugOf(p.EN) {
			t.Errorf("%s: vi %q and en %q slug the same", p.Key, p.VI, p.EN)
		}
	}
}

// Both names are length-checked, including the suffix that disambiguation may add.
func TestBuildChecksTheEnglishLengthToo(t *testing.T) {
	in := fixture()
	long := ""
	for i := 0; i < 199; i++ {
		long += "a"
	}
	in.crawled["c0014"] = crawledRec{Name: "Hàng ngắn", Brand: "X", Price: 1000, URL: "https://x.test/do-choi-em-be/h-14.html"}
	in.en["c0014"] = long
	res := build(in)
	for _, p := range res.out.Products {
		if len([]rune(p.EN)) > maxNameRunes || len([]rune(p.VI)) > maxNameRunes {
			t.Errorf("%s: a name is over %d runes", p.Key, maxNameRunes)
		}
	}
	if res.skipped["c0014"] == "" {
		t.Errorf("a 199-rune English name must be skipped, skipped = %v", res.skipped)
	}
}

// A brand literally named "Other" is the default brand, not a second one.
func TestBuildHasOneOtherBrand(t *testing.T) {
	in := fixture()
	in.base.Brands = []brand{{Key: "animo", Name: "Animo", Origin: "VN"}} // no "other" in the base
	in.crawled["c0015"] = crawledRec{Name: "Hàng O", Brand: "Other", Price: 1000, URL: "https://x.test/do-choi-em-be/o-15.html"}
	in.crawled["c0016"] = crawledRec{Name: "Hàng P", Brand: "", Price: 1000, URL: "https://x.test/do-choi-em-be/p-16.html"}
	in.en["c0015"], in.en["c0016"] = "Item O", "Item P"
	seen := map[string]int{}
	for _, b := range build(in).out.Brands {
		seen[b.Key]++
	}
	for k, n := range seen {
		if n > 1 {
			t.Errorf("brand identifier %q appears %d times", k, n)
		}
	}
}

func TestProductID(t *testing.T) {
	for in, want := range map[string]string{
		"https://x.test/sua-bot/meiji-800g-27426.html": "27426",
		"https://x.test/a/b.html":                      "",
		"not a url":                                    "",
	} {
		if got := productID(in); got != want {
			t.Errorf("productID(%q) = %q, want %q", in, got, want)
		}
	}
}
