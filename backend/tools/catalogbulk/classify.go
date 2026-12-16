package main

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/duc97/Baby-Home-E-commerce/backend/tools/internal/slug"
)

const noAgeLimit = 32767 // products.age_max_months for "no upper limit"

type rule struct {
	cat string
	re  *regexp.Regexp
}

func rules(pairs ...string) []rule {
	out := make([]rule, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, rule{pairs[i], regexp.MustCompile(pairs[i+1])})
	}
	return out
}

// segmentRules read the source site's own section (the first path segment, already a clean
// slug). Order matters: the first match wins, so the specific sections come before the broad
// ones (bo-sung "supplements" before bo- "outfit sets").
var segmentRules = rules(
	"sua-bau", `^sua-bau`,
	"sua-cong-thuc", `^(sua-bot(-0-12-thang|-1-den-3-tuoi)?|sua-dac-tri)$`,
	"sua", `^(sua-tuoi|sua-hat|sua-tiet-trung|sua-bot-pha-san|thuc-uong-dinh-duong)`,
	"do-dung", `^(binh-sua|the-gioi-binh-sua|binh-ly|binh-u-sua|binh-giu-nhiet|num-ty|ty-ngam|chen-muong|do-dung-an-uong|do-dung-be-ngu|diu-em|dai-di-xe|mu-bao-hiem|tham-xop|moc-phoi|nem-man|xe-day|ghe-an-dam|thau-ghe-tam|co-rua|may-ham-sua|may-tiet-trung|chan-men|goi-cho-be|xay-yem|tam-lot)`,
	"cham-soc-me", `^(cham-soc-me|san-pham-cho-me|thoi-trang-bau|do-lot-vo-me-bau|bang-ve-sinh-sau-sinh|dung-dich-ve-sinh-phu-nu|lam-dep-phu-khoa|kem-tri-ran|tui-tru-sua|may-hut-sua|nuoc-yen-cho-me)`,
	"suc-khoe", `^(vitamin|bo-sung|men-vi-sinh|dau-suc-khoe|tang-de-khang|ha-sot|tai-mui-hong|cham-soc-suc-khoe|an-toan-bao-ve|tri-muoi|dung-cu-hut-mui)`,
	"ta", `^(bim-ta|ta-quan|ta-dan|ta-nguoi-lon|mieng-lot|khan-uot|khan-giay|khan-kho|khan-vai-kho|khau-trang-khan-voan|giay-uot)`,
	"tam-goi", `^(tam-goi|sua-tam|nuoc-giat|nuoc-xa|giat-xa|cham-soc-da|cham-soc-co-the|dau-massage|phan-rom|duong-da|ve-sinh|kem-danh-rang|ban-chai-nuou|dung-cu-ve-sinh|nuoc-rua|khan-tam|nuoc-hoa|chong-ham|bam-mong-tay)`,
	"andam", `^(an-dam|banh|chao-an-dam|bot-an-dam|pho-mai|thuc-pham|dinh-duong-dong-lo|thuc-an-nghien|cho-be-an|gummies|nuoc-ep|nuoc-yen)`,
	"quanao", `^(thoi-trang|bo-mac|bo-quan-ao|bo-bodysuit|bo-so-sinh|bodysuit|quan-ao|ao-|dam-|non-|vo-so-sinh|khan-choang|giay|quan-|do-so-sinh)`,
	"dochoi", `^(do-choi|lap-rap|thu-bong|boc-dan|khoa-hoc|nhap-vai|ky-nang|luc-lac|bong-banh|xe-truot|phuong-tien|chut-chit|bup-be|tri-tue)`,
)

// nameRules decide when the section is a generic bucket ("san-pham-cho-be-duoi-2-tuoi"). They
// read the diacritic-free name; no match leaves the product in "khac".
var nameRules = rules(
	"sua-bau", `\b(sua bau|sua cho me)\b`,
	"sua", `\bsua bot pha san\b`,
	"sua-cong-thuc", `\b(sua bot|cong thuc|spdd|spddct|infant formula|formula|infinipro)\b|^(combo [0-9]+ )?(lon |hop )?sua .*\b[0-9]{3,4} ?g\b`,
	"sua", `\bsua (tuoi|nuoc|hat|chua|hop|dinh duong|dau nanh|gao)\b`,
	"ta", `\b(bim|ta quan|ta dan|khan uot|mieng lot)\b`,
	"suc-khoe", `\b(vitamin|canxi|dha|men vi sinh|siro|nhiet ke|hut mui|collagen|omega|tang de khang|probiotic)\b`,
	"tam-goi", `\b(sua tam|dau goi|tam goi|nuoc giat|nuoc xa|nuoc rua|kem chong|kem duong|kem danh rang|ban chai|dau massage|lotion|xa phong|cat mong tay)\b`,
	"andam", `\b(an dam|banh|chao|thach|pho mai|ngu coc|ruoc|nuoc ep|yen mach|rong bien|mi|bun|nui)\b`,
	"do-dung", `\b(binh sua|num ty|ty ngam|chen|muong|binh nuoc|xe day|nem|chan men|ghe|thau|may hut|ba lo)\b`,
	"quanao", `\b(ao|quan|dam|vay|bodysuit|non|tat|giay|dep|sandal|khan choang)\b`,
	"dochoi", `\b(do choi|lap rap|xep hinh|thu bong|bup be|xe truot|luc lac|robot|puzzle|mo hinh)\b`,
)

const otherCategory = "khac"

// overrides read the name before the section: a health supplement stays one wherever it is sold.
var overrides = rules("suc-khoe", `thuc pham bao ve suc khoe`)

// A bucket is a section broader than its name. Its own rules read the product name first, then
// its default applies; an empty default hands the product on to the general name rules.
type bucket struct {
	section *regexp.Regexp
	rules   []rule
	def     string
}

var buckets = []bucket{
	// "Sữa bột cho mẹ" also holds formula for older children
	{regexp.MustCompile(`^sua-bot-cho-me`), rules(
		"sua-bau", `\b(sua bau|me bau|mom|mum|cho me)\b`,
		"sua-cong-thuc", `\b(so [0-9]|kodomil|growplus|formula|tren [0-9]+ tuoi)\b`), "sua-bau"},
	// "Dinh dưỡng cho mẹ" holds drinks and snacks too
	{regexp.MustCompile(`^dinh-duong-cho-me`), rules("sua-bau", `\b(sua bau|sua cho me|me bau)\b`), "cham-soc-me"},
	{regexp.MustCompile(`^(dang-nuoc|dang-bot)`), nil, ""},
}

// nonProductSection lists sections that do not belong in a mother-and-baby catalog: the
// retailer's own app and memberships, gift cards, free gifts, adult items.
var (
	nonProductSection = regexp.MustCompile(`^(ung-dung-me-va-be|qua-tang-khong-ban|qua-va-the-mua-hang|gel-condom)`)
	nonProductName    = regexp.MustCompile(`\b(hoi vien|the qua|voucher|phieu mua hang|e-gift|bao cao su|condom|nguoi lon|ensure|listerine)\b`)
)

// notAProduct reports a page that is no goods for this catalog: a membership, gift card, free
// gift or adult item.
func notAProduct(segment, name string) bool {
	return nonProductSection.MatchString(segment) || nonProductName.MatchString(slug.Fold(name))
}

// categoryOf is the product's category key: the site's own section when it is specific, else
// the name, else "khac". A heuristic for dev data, not a catalog editor's decision.
func categoryOf(segment, name string) string {
	folded := slug.Fold(name)
	for _, r := range overrides {
		if r.re.MatchString(folded) {
			return r.cat
		}
	}
	for _, b := range buckets {
		if !b.section.MatchString(segment) {
			continue
		}
		for _, r := range b.rules {
			if r.re.MatchString(folded) {
				return r.cat
			}
		}
		if b.def != "" {
			return b.def
		}
		break
	}
	for _, r := range segmentRules {
		if r.re.MatchString(segment) {
			return r.cat
		}
	}
	for _, r := range nameRules {
		if r.re.MatchString(folded) {
			return r.cat
		}
	}
	return otherCategory
}

var (
	ageMonths    = regexp.MustCompile(`(\d+)\s*-\s*(\d+)\s*(?:thang|m)\b`)
	ageYears     = regexp.MustCompile(`(\d+)\s*-\s*(\d+)\s*(?:tuoi|y|t)\b`)
	ageNewborn   = regexp.MustCompile(`\bnb\s*-\s*(\d+)\s*m\b`)
	ageFromMonth = regexp.MustCompile(`\b(?:tren|tu)\s+(\d+)\s*thang`)
	ageAtLeast   = regexp.MustCompile(`\b(?:tren|tu)\s+(\d+)\s*tuoi|\b(\d+)\s*\+\s*tuoi`)
	ageBelow     = regexp.MustCompile(`\bduoi\s+(\d+)\s*tuoi`)
	// bodyWeightKg matches the child's weight a nappy is made for, not the pack's: a range
	// ("12-17kg"), a one-sided bound (">15kg", "trên 13kg", "15kg+").
	bodyWeightKg = regexp.MustCompile(`\d+(?:[.,]\d+)?\s*-\s*\d+(?:[.,]\d+)?\s*kg|[><]\s*=?\s*\d+(?:[.,]\d+)?\s*kg|\b(?:tren|duoi)\s+\d+(?:[.,]\d+)?\s*kg|\d+(?:[.,]\d+)?\s*kg\s*\+`)
	sizeInName   = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s*(kg|ml|g|l)\b`)
)

// ageRange reads "[min, max)" in months from the name, or nil when it states none. A reversed
// or impossible range is ignored rather than guessed at.
func ageRange(name string) []int {
	n := slug.Fold(name)
	var lo, hi int
	switch {
	case ageMonths.MatchString(n):
		m := ageMonths.FindStringSubmatch(n)
		lo, hi = atoi(m[1]), atoi(m[2])
	case ageYears.MatchString(n):
		m := ageYears.FindStringSubmatch(n)
		lo, hi = atoi(m[1])*12, atoi(m[2])*12
	case ageNewborn.MatchString(n):
		lo, hi = 0, atoi(ageNewborn.FindStringSubmatch(n)[1])
	case ageFromMonth.MatchString(n):
		lo, hi = atoi(ageFromMonth.FindStringSubmatch(n)[1]), noAgeLimit
	case ageAtLeast.MatchString(n):
		m := ageAtLeast.FindStringSubmatch(n)
		lo, hi = atoi(m[1]+m[2])*12, noAgeLimit // one of the two groups is empty
	case ageBelow.MatchString(n):
		lo, hi = 0, atoi(ageBelow.FindStringSubmatch(n)[1])*12
	default:
		return nil
	}
	if lo < 0 || hi <= lo || hi > noAgeLimit {
		return nil
	}
	return []int{lo, hi}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

const minWeight = 10 // grams: no packed product is lighter

// defaultWeight is the usual packed weight in grams of a product whose name gives no size.
var defaultWeight = map[string]int{
	"sua": 900, "sua-cong-thuc": 900, "sua-bau": 900, "ta": 1200, "andam": 200, "quanao": 150,
	"dochoi": 400, "do-dung": 400, "tam-goi": 300, "suc-khoe": 100, "cham-soc-me": 300, otherCategory: 300,
}

// weightGrams reads the first size in the name (g, kg, ml, l; ml and l count as grams and
// kilograms of water), ignoring body-weight ranges such as "12-17kg" and implausible values;
// else the category's usual weight. Never 0.
func weightGrams(name, cat string) int {
	n := bodyWeightKg.ReplaceAllString(slug.Fold(name), "")
	if m := sizeInName.FindStringSubmatch(n); m != nil {
		v, err := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
		if err == nil {
			grams := v
			if m[2] == "kg" || m[2] == "l" {
				grams = v * 1000
			}
			if grams >= 1 && grams <= 30000 {
				return max(minWeight, int(grams+0.5))
			}
		}
	}
	if w, ok := defaultWeight[cat]; ok {
		return w
	}
	return defaultWeight[otherCategory]
}

var shelfLife = map[string]int{
	"sua": 12, "sua-cong-thuc": 18, "sua-bau": 18, "andam": 12, "tam-goi": 24, "suc-khoe": 24, "cham-soc-me": 24,
}

// shelfLifeMonths is the typical shelf life by category; 0 means no expiry date (clothes, toys).
func shelfLifeMonths(cat string) int { return shelfLife[cat] }

func isOrganic(name string) bool {
	n := slug.Fold(name)
	return strings.Contains(n, "organic") || strings.Contains(n, "huu co")
}

var bpaFree = regexp.MustCompile(`bpa free|bpa-free|khong bpa|free bpa|0% bpa`)

func isBPAFree(name string) bool { return bpaFree.MatchString(slug.Fold(name)) }

var (
	// feedingBottleOrTeat finds a bottle or teat anywhere in the name ("Combo 2 Bình sữa Avent",
	// "Vỉ 2 núm ty"); a pacifier ("ty ngậm") is not covered by the rule.
	feedingBottleOrTeat = regexp.MustCompile(`\b(binh sua|num ty|num vu|ty binh)\b`)
	// notABottle names what is merely about a bottle: a cleaner, an appliance, a case, a brush.
	notABottle = regexp.MustCompile(`\b(nuoc rua|dung dich|co rua|ve sinh|may|hop|tui|gia|ke|khan|bo ve sinh|tiet trung|ham sua)\b`)
)

// promotionRestricted marks what backend-plan.html §13 bars from promotions: infant formula and
// feeding bottles and teats for children under 24 months. A product is covered when any child
// under 24 months may use it: its minimum age is below 24, or unknown.
func promotionRestricted(cat, name string, age []int) bool {
	young := len(age) == 0 || age[0] < 24
	switch cat {
	case "sua-cong-thuc":
		return young
	case "do-dung":
		n := slug.Fold(name)
		return young && feedingBottleOrTeat.MatchString(n) && !notABottle.MatchString(n)
	}
	return false
}

var pregnancy = regexp.MustCompile(`\b(bau|mang thai|thai ky|truoc sinh)\b`)

func audience(cat, name string) string {
	if cat != "sua-bau" && cat != "cham-soc-me" {
		return "BABY"
	}
	if pregnancy.MatchString(slug.Fold(name)) {
		return "PREGNANCY"
	}
	return "MOTHER"
}

// brandKey is the brand's stable key; a missing brand is "other".
func brandKey(name string) string {
	if k := slug.Make(strings.TrimSpace(name)); k != "" {
		return k
	}
	return "other"
}
