package main

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/duc97/Baby-Home-E-commerce/backend/tools/internal/slug"
)

const (
	maxNameRunes   = 200 // product_translations.name
	otherBrandName = "Thương hiệu khác"
)

// These mirror catalogseed's sources.json, which is what the output is read back as.
type brand struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Origin string `json:"origin,omitempty"`
}

type category struct {
	Key    string `json:"key"`
	Parent string `json:"parent,omitempty"`
	VI     string `json:"vi"`
	EN     string `json:"en"`
	Sort   int    `json:"sort"`
}

type product struct {
	Key                 string `json:"key"`
	Category            string `json:"category"`
	Brand               string `json:"brand"`
	VI                  string `json:"vi"`
	EN                  string `json:"en"`
	Price               int64  `json:"price"`
	Audience            string `json:"audience,omitempty"` // empty = BABY
	Age                 []int  `json:"age_months,omitempty"`
	WeightG             int    `json:"weight_g"`
	ShelfLifeMonths     int    `json:"shelf_life_months,omitempty"`
	Organic             bool   `json:"organic,omitempty"`
	BPAFree             bool   `json:"bpa_free,omitempty"`
	PromotionRestricted bool   `json:"promotion_restricted,omitempty"`
}

type sources struct {
	Note       string     `json:"note"`
	Brands     []brand    `json:"brands"`
	Categories []category `json:"categories"`
	Products   []product  `json:"products"`
}

// crawledRec is the part of the crawler's products.json this tool reads.
type crawledRec struct {
	Name  string `json:"name"`
	Brand string `json:"brand"`
	Price int64  `json:"price_vnd"`
	URL   string `json:"url"`
}

// baseProduct is a product of the committed catalog (sources.json). Path is the page it came
// from, so the same page crawled again is not added a second time.
type baseProduct struct {
	Key  string `json:"key"`
	Path string `json:"path"`
	VI   string `json:"vi"`
	EN   string `json:"en"`
}

type baseFile struct {
	Brands     []brand       `json:"brands"`
	Categories []category    `json:"categories"`
	Products   []baseProduct `json:"products"`
}

type input struct {
	crawled map[string]crawledRec
	base    baseFile
	en      map[string]string // product key -> English name
}

type todoItem struct {
	Key string `json:"key"`
	VI  string `json:"vi"`
}

type result struct {
	out     sources
	todo    []todoItem        // names still waiting for an English translation
	skipped map[string]string // key -> why it was left out
	perCat  map[string]int
}

// extraCategories are added to the committed catalog's: what the crawl covers beyond it.
var extraCategories = []category{
	{Key: "tam-goi", VI: "Tắm gội & chăm sóc", EN: "Bath & skincare", Sort: 6},
	{Key: "suc-khoe", VI: "Vitamin & sức khỏe", EN: "Vitamins & health", Sort: 7},
	{Key: "do-dung", VI: "Đồ dùng cho bé", EN: "Baby gear", Sort: 8},
	{Key: "cham-soc-me", VI: "Chăm sóc mẹ", EN: "Mother care", Sort: 9},
	{Key: otherCategory, VI: "Sản phẩm khác", EN: "Other products", Sort: 10},
}

func slugOf(s string) string { return slug.Make(s) }

var productIDRe = regexp.MustCompile(`-([0-9]+)\.html$`)

// productID is the numeric id the source site ends its product URLs with, or "".
func productID(pageURL string) string {
	u, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}
	if m := productIDRe.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

func urlPath(pageURL string) string {
	u, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Path, "/")
}

func firstSegment(pageURL string) string {
	seg, _, _ := strings.Cut(urlPath(pageURL), "/")
	return seg
}

// fits reports whether name stays within the schema's limit even after uniqueName appends the
// site's product id and the key.
func fits(name, id, key string) bool {
	return utf8.RuneCountInString(name)+1+utf8.RuneCountInString(id)+1+utf8.RuneCountInString(key) <= maxNameRunes
}

// uniqueName returns name, or name with the site's product id (then also the key) appended,
// whichever has a slug not yet used; it records the slug it settles on.
func uniqueName(name, id, key string, used map[string]bool) string {
	candidates := []string{name}
	if id != "" {
		candidates = append(candidates, name+" "+id)
	}
	candidates = append(candidates, name+" "+id+" "+key)
	for _, c := range candidates {
		if s := slugOf(c); s != "" && !used[s] {
			used[s] = true
			return c
		}
	}
	return name + " " + key // unreachable: the key is unique
}

// build turns crawled products into a sources file. Products whose English name is missing
// are not emitted: they are returned in todo, to be translated and the tool run again.
func build(in input) result {
	res := result{skipped: map[string]string{}, perCat: map[string]int{}}

	basePaths := map[string]bool{}
	usedVI, usedEN := map[string]bool{}, map[string]bool{}
	for _, p := range in.base.Products {
		basePaths[p.Path] = true
		usedVI[slugOf(p.VI)] = true
		usedEN[slugOf(p.EN)] = true
	}
	brands := slices.Clone(in.base.Brands)
	brandBySlug := map[string]string{} // brands.slug is unique: one brand per slug of its name
	haveBrand := map[string]bool{}     // and so is the brand identifier
	for _, b := range brands {
		brandBySlug[slugOf(b.Name)] = b.Key
		haveBrand[b.Key] = true
	}
	if _, ok := brandBySlug[slugOf(otherBrandName)]; !ok { // products with no brand need one
		brands = append(brands, brand{Key: "other", Name: otherBrandName})
		brandBySlug[slugOf(otherBrandName)] = "other"
		haveBrand["other"] = true
	}

	keys := make([]string, 0, len(in.crawled))
	for k := range in.crawled {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	for _, key := range keys {
		rec := in.crawled[key]
		name := strings.Join(strings.Fields(rec.Name), " ")
		switch {
		case name == "":
			res.skipped[key] = "no name"
			continue
		case !fits(name, productID(rec.URL), key):
			res.skipped[key] = "name too long"
			continue
		case rec.Price <= 0:
			res.skipped[key] = "no price"
			continue
		case notAProduct(firstSegment(rec.URL), name):
			res.skipped[key] = "out of scope (membership, gift card, free gift, adult item)"
			continue
		case basePaths[urlPath(rec.URL)]:
			res.skipped[key] = "already in the committed catalog"
			continue
		}
		en := strings.Join(strings.Fields(in.en[key]), " ")
		if en == "" {
			res.todo = append(res.todo, todoItem{Key: key, VI: name})
			continue
		}
		if !fits(en, productID(rec.URL), key) {
			res.skipped[key] = "English name too long"
			continue
		}

		cat := categoryOf(firstSegment(rec.URL), name)
		age := ageRange(name)
		bk, ok := brandBySlug[slugOf(rec.Brand)]
		if slugOf(rec.Brand) == "" {
			bk, ok = brandBySlug[slugOf(otherBrandName)], true
		}
		if !ok {
			bk = brandKey(rec.Brand)
			brandBySlug[slugOf(rec.Brand)] = bk
			if !haveBrand[bk] { // else it is a base brand spelled differently
				haveBrand[bk] = true
				brands = append(brands, brand{Key: bk, Name: strings.TrimSpace(rec.Brand)})
			}
		}
		vi := uniqueName(name, productID(rec.URL), key, usedVI)
		enName := uniqueName(en, productID(rec.URL), key, usedEN)
		if vi != enName && slugOf(vi) == slugOf(enName) {
			enName = vi // a translation that only lost its diacritics is no translation: catalogseed rejects it
		}
		p := product{
			Key: key, Category: cat, Brand: bk,
			VI:    vi,
			EN:    enName,
			Price: rec.Price, Age: age, WeightG: weightGrams(name, cat), ShelfLifeMonths: shelfLifeMonths(cat),
			Organic: isOrganic(name), BPAFree: isBPAFree(name), PromotionRestricted: promotionRestricted(cat, name, age),
		}
		if a := audience(cat, name); a != "BABY" {
			p.Audience = a
		}
		res.out.Products = append(res.out.Products, p)
		res.perCat[cat]++
	}

	cats := slices.Clone(in.base.Categories)
	have := map[string]bool{}
	for _, c := range cats {
		have[c.Key] = true
	}
	for _, c := range extraCategories {
		if !have[c.Key] {
			cats = append(cats, c)
		}
	}
	res.out.Brands, res.out.Categories = brands, cats
	res.out.Note = fmt.Sprintf("Bulk dev catalog derived from a crawl: gitignored, personal non-commercial study use. %d products.", len(res.out.Products))
	return res
}
