package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRobotsSitemaps(t *testing.T) {
	txt := "User-agent: *\nDisallow: /cart\n# Sitemap: https://x.test/commented.xml\nSitemap: https://x.test/a.xml\nsitemap:   https://x.test/b.xml  \n"
	got := robotsSitemaps(txt)
	want := []string{"https://x.test/a.xml", "https://x.test/b.xml"}
	if !slices.Equal(got, want) {
		t.Errorf("robotsSitemaps = %v, want %v", got, want)
	}
}

func TestParseSitemap(t *testing.T) {
	index := `<?xml version="1.0"?><sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
	  <sitemap><loc>https://x.test/p1.xml</loc></sitemap><sitemap><loc> https://x.test/p2.xml </loc></sitemap></sitemapindex>`
	children, pages, err := parseSitemap([]byte(index))
	if err != nil || !slices.Equal(children, []string{"https://x.test/p1.xml", "https://x.test/p2.xml"}) || len(pages) != 0 {
		t.Errorf("index = %v %v %v", children, pages, err)
	}

	urlset := `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>https://x.test/a/b-1.html</loc></url></urlset>`
	children, pages, err = parseSitemap([]byte(urlset))
	if err != nil || len(children) != 0 || !slices.Equal(pages, []string{"https://x.test/a/b-1.html"}) {
		t.Errorf("urlset = %v %v %v", children, pages, err)
	}

	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write([]byte(urlset))
	_ = w.Close()
	if _, pages, err := parseSitemap(gz.Bytes()); err != nil || len(pages) != 1 {
		t.Errorf("gzip = %v %v", pages, err)
	}

	if _, _, err := parseSitemap([]byte("<html>not a sitemap")); err == nil {
		t.Error("garbage must be an error")
	}
}

func TestProductPath(t *testing.T) {
	site := "https://x.test"
	for loc, want := range map[string]string{
		"https://x.test/sua-bot/meiji-800g-0-12-thang-27426.html": "sua-bot/meiji-800g-0-12-thang-27426.html",
		"https://x.test/ta-bim/bobby-42703.html":                  "ta-bim/bobby-42703.html",
	} {
		if got, ok := productPath(site, loc); !ok || got != want {
			t.Errorf("productPath(%q) = %q, %v", loc, got, ok)
		}
	}
	for _, loc := range []string{
		"https://x.test/sua-bot.html",                 // a category page, not a product
		"https://x.test/sua-bot/meiji-800g.html",      // no numeric id
		"https://x.test/a/b/c-1.html",                 // too deep
		"https://x.test/sua-bot/meiji-1.html?x=1",     // query
		"https://other.test/sua-bot/meiji-1.html",     // another host
		"http://x.test/sua-bot/meiji-1.html",          // not https
		"https://x.test/Sua-Bot/Meiji-1.html",         // not the lowercase shape of the site
		"https://x.test/../sua-bot/meiji-1.html",      // traversal
		"https://x.test/sua-bot/meiji-1.html#frag",    // fragment
		"https://x.test:8443/sua-bot/meiji-1.html",    // port
		"https://user@x.test/sua-bot/meiji-1.html",    // userinfo
		"https://x.test/sua-bot/meiji-1.html%0d%0a",   // escapes
		"https://x.test/sua-bot/meiji-1.html/extra-2", // trailing path
	} {
		if got, ok := productPath(site, loc); ok {
			t.Errorf("productPath(%q) = %q, want rejection", loc, got)
		}
	}
}

func TestPickSpreadIsEvenAndDeterministic(t *testing.T) {
	var all []string
	for _, seg := range []string{"a", "b", "c"} {
		n := map[string]int{"a": 10, "b": 2, "c": 5}[seg]
		for i := 0; i < n; i++ {
			all = append(all, fmt.Sprintf("%s/p-%d.html", seg, i+1))
		}
	}
	got := pickSpread(all, 9)
	if len(got) != 9 {
		t.Fatalf("len = %d, want 9", len(got))
	}
	count := map[string]int{}
	for _, p := range got {
		count[strings.SplitN(p, "/", 2)[0]]++
	}
	if count["a"] != 4 || count["b"] != 2 || count["c"] != 3 {
		t.Errorf("per segment = %v, want a:4 b:2 (all it has) c:3", count)
	}
	reversed := slices.Clone(all)
	slices.Reverse(reversed)
	if !slices.Equal(got, pickSpread(reversed, 9)) {
		t.Error("the pick must not depend on the input order")
	}
	if got := pickSpread(all, 100); len(got) != len(all) {
		t.Errorf("asking for more than exists returns all, got %d", len(got))
	}
	if got := pickSpread(all, 0); len(got) != 0 {
		t.Errorf("n=0 = %v", got)
	}
	if got := pickSpread(append(all, all...), 100); len(got) != len(all) {
		t.Errorf("duplicates must collapse, got %d", len(got))
	}
}

// discover reads robots.txt's Sitemap lines, walks the index, keeps product pages only,
// and honours robots.txt for every request it makes.
func TestDiscoverWalksTheSitemap(t *testing.T) {
	hits := map[string]int{}
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		switch r.URL.Path {
		case "/robots.txt":
			_, _ = fmt.Fprintf(w, "User-agent: *\nDisallow: /secret-sitemap.xml\nSitemap: %s/index.xml\n", srv.URL)
		case "/index.xml":
			_, _ = fmt.Fprintf(w, `<sitemapindex><sitemap><loc>%[1]s/products.xml</loc></sitemap><sitemap><loc>%[1]s/secret-sitemap.xml</loc></sitemap><sitemap><loc>https://elsewhere.test/x.xml</loc></sitemap></sitemapindex>`, srv.URL)
		case "/products.xml":
			_, _ = fmt.Fprintf(w, `<urlset><url><loc>%[1]s/sua-bot/a-1.html</loc></url><url><loc>%[1]s/sua-bot/b-2.html</loc></url><url><loc>%[1]s/do-choi/c-3.html</loc></url><url><loc>%[1]s/gioi-thieu.html</loc></url></urlset>`, srv.URL)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &crawler{client: srv.Client(), delay: 0, robots: map[string]robots{}, maxImages: 1}
	paths, err := c.discover(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"do-choi/c-3.html", "sua-bot/a-1.html", "sua-bot/b-2.html"}
	slices.Sort(paths)
	if !slices.Equal(paths, want) {
		t.Errorf("paths = %v, want %v", paths, want)
	}
	if hits["/secret-sitemap.xml"] != 0 {
		t.Error("a sitemap disallowed by robots.txt must not be fetched")
	}
}

func TestDiscoverFallsBackToSitemapXMLWithoutRobots(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sitemap.xml":
			_, _ = fmt.Fprintf(w, `<urlset><url><loc>%s/a/b-1.html</loc></url></urlset>`, srv.URL)
		default:
			http.NotFound(w, r) // robots.txt: 404 = no restrictions and no Sitemap line
		}
	}))
	defer srv.Close()
	c := &crawler{client: srv.Client(), robots: map[string]robots{}, maxImages: 1}
	paths, err := c.discover(srv.URL)
	if err != nil || !slices.Equal(paths, []string{"a/b-1.html"}) {
		t.Errorf("paths = %v, %v", paths, err)
	}
}

func TestWriteDiscoveredNumbersKeysAndRefusesToOverwrite(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bulk", "sources.json")
	if err := writeDiscovered(file, "https://x.test", []string{"a/p-1.html", "b/q-2.html"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file) // #nosec G304 -- a path inside t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	var got sources
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Site != "https://x.test" || len(got.Products) != 2 || got.Products[0].Key != "c0001" || got.Products[1].Key != "c0002" || got.Products[1].Path != "b/q-2.html" {
		t.Errorf("sources = %+v", got)
	}
	if err := writeDiscovered(file, "https://x.test", []string{"c/r-3.html"}); err == nil {
		t.Error("an existing sources file must not be overwritten")
	}
}
