package main

import (
	"slices"
	"testing"
)

const page = `<html><head>
<script type="application/ld+json">{"@context":"https://schema.org","@type":"WebSite","name":"x"}</script>
<script type="application/ld+json">
{"@context":"https://schema.org","@type":"Product","name":"Short","offers":{"@type":"Offer","price":"1"}}
</script>
<script type="application/ld+json">
{"@context":"https://schema.org","@type":"Product","name":"Sữa Meiji Infant Formula 800g",
 "brand":{"@type":"Brand","name":"Meiji"},
 "description":"<p>Sữa cho bé&nbsp;<b>0–12 tháng</b>.</p>\n<p>Nhập khẩu   Nhật Bản.</p>",
 "image":["https://cdn.example/a.jpg", "https://cdn.example/b.jpg"],
 "sku":"27426","gtin":"4902705116542","category":"Sữa bột",
 "offers":[{"@type":"Offer","price":589000,"priceCurrency":"VND"}]}
</script>
</head></html>`

func TestExtractPicksTheRichestProduct(t *testing.T) {
	p, ok := extractProduct(page)
	if !ok {
		t.Fatal("no product found")
	}
	if p.Name != "Sữa Meiji Infant Formula 800g" || p.Brand != "Meiji" || p.Price != 589000 ||
		p.SKU != "27426" || p.GTIN != "4902705116542" || p.Category != "Sữa bột" {
		t.Errorf("product = %+v", p)
	}
	if !slices.Equal(p.Images, []string{"https://cdn.example/a.jpg", "https://cdn.example/b.jpg"}) {
		t.Errorf("images = %v", p.Images)
	}
	if p.Description != "Sữa cho bé 0–12 tháng. Nhập khẩu Nhật Bản." {
		t.Errorf("description = %q (HTML stripped, entities decoded, whitespace collapsed)", p.Description)
	}
}

func TestExtractHandlesTheOtherShapes(t *testing.T) {
	for name, tc := range map[string]struct {
		html   string
		brand  string
		price  int64
		images []string
	}{
		"brand string, single image, offer object": {
			`<script type="application/ld+json">{"@type":"Product","name":"A","brand":"Bobby","image":"https://c/x.png","offers":{"price":"245000"}}</script>`,
			"Bobby", 245000, []string{"https://c/x.png"},
		},
		"ImageObject, AggregateOffer, @graph": {
			`<script type="application/ld+json">{"@graph":[{"@type":"Product","name":"B","image":{"@type":"ImageObject","url":"https://c/y.webp"},"offers":{"@type":"AggregateOffer","lowPrice":99000}}]}</script>`,
			"", 99000, []string{"https://c/y.webp"},
		},
		"price with decimals": {
			`<script type="application/ld+json">{"@type":"Product","name":"C","offers":{"price":"120000.00"}}</script>`,
			"", 120000, nil,
		},
	} {
		p, ok := extractProduct(tc.html)
		if !ok || p.Brand != tc.brand || p.Price != tc.price || !slices.Equal(p.Images, tc.images) {
			t.Errorf("%s: %+v (ok=%v)", name, p, ok)
		}
	}
}

func TestExtractIgnoresPagesWithoutAProduct(t *testing.T) {
	if _, ok := extractProduct(`<script type="application/ld+json">{"@type":"WebSite"}</script><script type="application/ld+json">{broken</script>`); ok {
		t.Error("found a product where there is none")
	}
}
