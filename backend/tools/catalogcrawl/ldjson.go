package main

import (
	"encoding/json"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxDescriptionRunes = 5000

var (
	ldJSON    = regexp.MustCompile(`(?is)<script[^>]+type=["']application/ld\+json["'][^>]*>(.*?)</script>`)
	blockTags = regexp.MustCompile(`(?i)<(br|/?p|/?div|/?li|/?ul|/?ol|/?h[1-6]|/?tr)\b[^>]*>`)
	anyTag    = regexp.MustCompile(`<[^>]*>`)
)

// product is what we keep from a page's schema.org/Product metadata.
type product struct {
	Name        string   `json:"name"`
	Brand       string   `json:"brand"`
	Description string   `json:"description"`
	SKU         string   `json:"sku"`
	GTIN        string   `json:"gtin"`
	Category    string   `json:"category"`
	Price       int64    `json:"price_vnd"`
	Images      []string `json:"images"`
}

// extractProduct reads the page's JSON-LD and returns its richest Product node: pages often
// carry several (a short one for reviews, a full one for the offer).
func extractProduct(page string) (product, bool) {
	var best product
	bestScore := 0
	for _, m := range ldJSON.FindAllStringSubmatch(page, -1) {
		var doc any
		if json.Unmarshal([]byte(strings.TrimSpace(m[1])), &doc) != nil {
			continue
		}
		walk(doc, func(node map[string]any) {
			if !isProduct(node) {
				return
			}
			p := toProduct(node)
			if s := p.score(); s > bestScore {
				best, bestScore = p, s
			}
		})
	}
	return best, bestScore > 0
}

// walk visits every object of a JSON-LD document, including inside arrays and @graph.
func walk(v any, visit func(map[string]any)) {
	switch t := v.(type) {
	case map[string]any:
		visit(t)
		if g, ok := t["@graph"]; ok {
			walk(g, visit)
		}
	case []any:
		for _, x := range t {
			walk(x, visit)
		}
	}
}

func isProduct(node map[string]any) bool {
	switch t := node["@type"].(type) {
	case string:
		return t == "Product"
	case []any:
		for _, x := range t {
			if x == "Product" {
				return true
			}
		}
	}
	return false
}

func toProduct(n map[string]any) product {
	return product{
		Name:        text(n["name"]),
		Brand:       nameOf(n["brand"]),
		Description: plainText(text(n["description"])),
		SKU:         text(n["sku"]),
		GTIN:        firstText(n, "gtin", "gtin13", "gtin8", "gtin14"),
		Category:    text(n["category"]),
		Price:       price(n["offers"]),
		Images:      images(n["image"]),
	}
}

func (p product) score() int {
	s := 0
	for _, f := range []string{p.Name, p.Brand, p.Description, p.SKU, p.GTIN, p.Category} {
		if f != "" {
			s++
		}
	}
	if p.Price > 0 {
		s++
	}
	return s + len(p.Images)
}

func text(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

func firstText(n map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := text(n[k]); s != "" {
			return s
		}
	}
	return ""
}

// nameOf reads "Brand" or {"@type":"Brand","name":"Brand"}.
func nameOf(v any) string {
	if m, ok := v.(map[string]any); ok {
		return text(m["name"])
	}
	return text(v)
}

// images reads a URL, a list of URLs, or ImageObject(s) with a url.
func images(v any) []string {
	var out []string
	switch t := v.(type) {
	case string:
		if t != "" {
			out = append(out, t)
		}
	case map[string]any:
		out = append(out, images(t["url"])...)
	case []any:
		for _, x := range t {
			out = append(out, images(x)...)
		}
	}
	return out
}

// price reads offers as an Offer, a list of Offers, or an AggregateOffer (lowPrice).
func price(v any) int64 {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			if p := price(x); p > 0 {
				return p
			}
		}
	case map[string]any:
		for _, k := range []string{"price", "lowPrice"} {
			if s := text(t[k]); s != "" {
				if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
					return int64(math.Round(f))
				}
			}
		}
	}
	return 0
}

// plainText turns description HTML into one line of text: block tags become spaces, inline
// tags disappear, entities are decoded, whitespace (incl. &nbsp;) collapses.
func plainText(s string) string {
	s = anyTag.ReplaceAllString(blockTags.ReplaceAllString(s, " "), "")
	s = strings.Join(strings.Fields(html.UnescapeString(s)), " ")
	if utf8.RuneCountInString(s) > maxDescriptionRunes {
		s = string([]rune(s)[:maxDescriptionRunes])
	}
	return s
}
