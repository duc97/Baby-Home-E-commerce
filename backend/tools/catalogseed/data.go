package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/duc97/Baby-Home-E-commerce/backend/tools/internal/slug"
)

const noAgeLimit = 32767 // products.age_max_months for "no upper limit"

var isoAlpha2 = regexp.MustCompile(`^[A-Z]{2}$`)

// sources is seed/sources.json: our own catalog data, committed.
type sources struct {
	Brands     []brand    `json:"brands"`
	Categories []category `json:"categories"`
	Products   []product  `json:"products"`
}

type brand struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Origin string `json:"origin"` // ISO 3166-1 alpha-2, empty when unknown
}

type category struct {
	Key    string `json:"key"`
	Parent string `json:"parent"`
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
	CompareAt           int64  `json:"compare_at"`
	Audience            string `json:"audience"`   // empty = BABY
	Age                 []int  `json:"age_months"` // [min, max); empty = no limit
	WeightG             int    `json:"weight_g"`
	ShelfLifeMonths     int    `json:"shelf_life_months"` // 0 = no expiry date (toys, clothes)
	Organic             bool   `json:"organic"`
	BPAFree             bool   `json:"bpa_free"`
	PromotionRestricted bool   `json:"promotion_restricted"`
}

func (p product) audience() string {
	if p.Audience == "" {
		return "BABY"
	}
	return p.Audience
}

func (p product) ageRange() (int, int) {
	if len(p.Age) == 0 {
		return 0, noAgeLimit
	}
	return p.Age[0], p.Age[1]
}

// extra is what the crawler adds for one product (seed/crawled/products.json); optional.
type extra struct {
	Description string   `json:"description"`
	Files       []string `json:"files"` // relative to the crawled dir, e.g. images/p1/1.webp
}

func loadSources(path string) (sources, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- operator-supplied path
	if err != nil {
		return sources{}, err
	}
	var s sources
	if err := json.Unmarshal(raw, &s); err != nil {
		return sources{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := s.validate(); err != nil {
		return sources{}, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// loadCrawled reads the crawler's output; a missing directory is not an error — the seed then
// has no descriptions or images, which is all the crawl adds.
func loadCrawled(dir string) (map[string]extra, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "products.json")) // #nosec G304 -- operator-supplied dir
	if errors.Is(err, os.ErrNotExist) {
		return map[string]extra{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]extra{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	for k, e := range out {
		e.Description = cleanDescription(e.Description)
		out[k] = e
	}
	return out, nil
}

var (
	// priceToken is a price fragment: a "giá [price_product ]" template token the source page never
	// filled, or a real price written into the text ("giá 126.750đ", "giá tốt 1.018.000đ"), which
	// goes stale the day the price changes.
	priceToken = regexp.MustCompile(`\s*giá(?:\s+(?:tốt|rẻ|chỉ từ|chỉ|từ))?\s*(?:\[[^\]]*\]|\d[\d.,]*\s*đ)`)
	// sentence is one run up to and including its closing punctuation; concatenated, the
	// pieces give back the text with its original spacing.
	sentence = regexp.MustCompile(`[^.!?]+[.!?]*`)
	// salesLine matches the retailer's own sales copy, which is not a fact about the product.
	salesLine = regexp.MustCompile(`(?i)con\s*cưng|concung|siêu thị|mua online|mua ngay|giao hàng|giao nhanh|tận nhà|\[[^\]]*\]`)
)

// cleanDescription keeps the sentences of a crawled description that describe the product, and
// drops template tokens and the retailer's sales lines. It may return "".
func cleanDescription(s string) string {
	s = priceToken.ReplaceAllString(s, "")
	var kept strings.Builder
	for _, piece := range sentence.FindAllString(s, -1) {
		if !salesLine.MatchString(piece) {
			kept.WriteString(piece)
		}
	}
	return strings.TrimSpace(kept.String())
}

func (s sources) product(key string) (product, bool) {
	for _, p := range s.Products {
		if p.Key == key {
			return p, true
		}
	}
	return product{}, false
}

func (s sources) withShelfLife() int {
	n := 0
	for _, p := range s.Products {
		if p.ShelfLifeMonths > 0 {
			n++
		}
	}
	return n
}

// validate checks what the schema would reject anyway, but names the product at fault, plus
// what it cannot check: references between entries and slugs that would collide.
func (s sources) validate() error {
	var errs []error
	brands := map[string]bool{}
	for _, b := range s.Brands {
		if b.Key == "" || b.Name == "" || brands[b.Key] {
			errs = append(errs, fmt.Errorf("brand %q: empty or duplicate", b.Key))
		}
		if b.Origin != "" && !isoAlpha2.MatchString(b.Origin) {
			errs = append(errs, fmt.Errorf("brand %q: origin %q is not ISO 3166-1 alpha-2", b.Key, b.Origin))
		}
		brands[b.Key] = true
	}
	cats := map[string]bool{}
	slugs := map[string]string{} // "<locale>/<slug>" -> owner
	claim := func(owner, locale, name string) {
		if name == "" {
			return // an optional (vi) name that is absent claims no slug
		}
		k := locale + "/" + slug.Make(name)
		if prev, dup := slugs[k]; dup {
			errs = append(errs, fmt.Errorf("%s: slug %q already used by %s", owner, k, prev))
		}
		slugs[k] = owner
	}
	for _, c := range s.Categories {
		if c.Key == "" || cats[c.Key] {
			errs = append(errs, fmt.Errorf("category %q: empty or duplicate", c.Key))
		}
		if c.Parent != "" && !cats[c.Parent] {
			errs = append(errs, fmt.Errorf("category %q: parent %q must be listed before it", c.Key, c.Parent))
		}
		cats[c.Key] = true
		if err := checkNames(c.EN, c.VI); err != nil {
			errs = append(errs, fmt.Errorf("category %q: %w", c.Key, err))
		}
		claim("category "+c.Key, "category-vi", c.VI)
		claim("category "+c.Key, "category-en", c.EN)
	}
	keys := map[string]bool{}
	for _, p := range s.Products {
		if err := p.validate(brands, cats); err != nil {
			errs = append(errs, err)
		}
		if keys[p.Key] {
			errs = append(errs, fmt.Errorf("product %q: duplicate key", p.Key))
		}
		keys[p.Key] = true
		claim("product "+p.Key, "vi", p.VI)
		claim("product "+p.Key, "en", p.EN)
		if p.VI != "" && p.VI != p.EN && slug.Make(p.VI) == slug.Make(p.EN) {
			errs = append(errs, fmt.Errorf("product %q: vi and en have the same slug %q", p.Key, slug.Make(p.VI)))
		}
	}
	return errors.Join(errs...)
}

func (p product) validate(brands, cats map[string]bool) error {
	var errs []error
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("product %q: "+format, append([]any{p.Key}, args...)...))
	}
	if p.Key == "" {
		bad("empty key")
	}
	if !brands[p.Brand] {
		bad("unknown brand %q", p.Brand)
	}
	if !cats[p.Category] {
		bad("unknown category %q", p.Category)
	}
	if err := checkNames(p.EN, p.VI); err != nil {
		bad("%v", err)
	}
	if p.Price <= 0 {
		bad("price must be > 0")
	}
	if p.CompareAt != 0 && p.CompareAt <= p.Price {
		bad("compare_at %d must be above price %d", p.CompareAt, p.Price)
	}
	if p.WeightG <= 0 {
		bad("weight_g must be > 0")
	}
	if p.ShelfLifeMonths < 0 {
		bad("shelf_life_months must be >= 0")
	}
	switch p.audience() {
	case "BABY", "MOTHER", "PREGNANCY":
	default:
		bad("audience %q is not BABY, MOTHER or PREGNANCY", p.Audience)
	}
	if len(p.Age) != 0 && (len(p.Age) != 2 || p.Age[0] < 0 || p.Age[1] <= p.Age[0] || p.Age[1] > noAgeLimit) {
		bad("age_months %v must be [min, max) with 0 <= min < max <= %d", p.Age, noAgeLimit)
	}
	return errors.Join(errs...)
}

// checkNames enforces the translation rule (docs/database-design.html §2.3): the en name is
// required, the vi one optional; a name that is given must fit the schema (≤ 200, the
// products limit — categories allow 120, which no seed name comes near) and slugify.
func checkNames(en, vi string) error {
	if strings.TrimSpace(en) == "" {
		return errors.New("en name is required")
	}
	for _, name := range []string{en, vi} {
		if name == "" {
			continue
		}
		if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 200 || slug.Make(name) == "" {
			return fmt.Errorf("name %q is blank, longer than 200 or has no slug", name)
		}
	}
	return nil
}
